package tunnel

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"homeserver/internal/packet"
)

// Make the waiting times shorter so that the tests end quickly.
func init() {
	lingerTime = time.Second
	askWhenQuiet = 500 * time.Millisecond
}

// startTCP is a server to use instead of sshd. It calls handle for every connection.
func startTCP(t *testing.T, handle func(*net.TCPConn)) string {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handle(c.(*net.TCPConn))
		}
	}()
	return ln.Addr().String()
}

// startEcho is a server that sends back what it receives.
func startEcho(t *testing.T) string {
	return startTCP(t, func(c *net.TCPConn) { io.Copy(c, c); c.Close() })
}

func startServer(t *testing.T, listen, target string) *Server {
	s, err := NewServer(listen, target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.conn.Close() })
	go s.Serve()
	return s
}

// startClient waits for TCP like mac_proxy does and returns its address.
func startClient(t *testing.T, server string) (string, *Client) {
	c, err := NewClient(server)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close(); c.conn.Close() })
	go c.Serve(ln)
	return ln.Addr().String(), c
}

// startBridge is a bridge between the two programs. For each packet it asks plan when to deliver it.
// An empty list means that the packet is lost, and two times mean that it is delivered twice.
func startBridge(t *testing.T, server string, plan func(packet.Type) []time.Duration) string {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	home := netip.MustParseAddrPort(server)
	go func() {
		var mac netip.AddrPort
		buf := make([]byte, 2000)
		for {
			n, from, err := conn.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			to := mac
			if from != home {
				mac, to = from, home
			}
			b := bytes.Clone(buf[:n])
			for _, delay := range plan(packet.Type(b[1])) {
				time.AfterFunc(delay, func() { conn.WriteToUDPAddrPort(b, to) })
			}
		}
	}()
	return conn.LocalAddr().String()
}

// echo checks that what was sent comes back unchanged.
func echo(addr string, msg []byte) error {
	c, err := net.Dial("tcp4", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	go func() {
		c.Write(msg)
		c.(*net.TCPConn).CloseWrite()
	}()
	got, err := io.ReadAll(c)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, msg) {
		return fmt.Errorf("sent %d bytes, but the %d bytes that came back are different", len(msg), len(got))
	}
	return nil
}

func echoMany(t *testing.T, addr string, count, size int) {
	var wg sync.WaitGroup
	for i := range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			msg := bytes.Repeat([]byte(fmt.Sprintf("stream %d ", i)), size/10)
			if err := echo(addr, msg); err != nil {
				t.Errorf("stream %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
}

// expectNoStreams checks that streams that ended are removed after a while.
func expectNoStreams(t *testing.T, name string, s *Session) {
	left := 0
	for range 50 {
		s.mu.Lock()
		left = 0
		for _, st := range s.streams {
			if st != nil {
				left++
			}
		}
		s.mu.Unlock()
		if left == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("%s still has %d streams", name, left)
}

// Many connections at the same time must not get mixed up, and must be removed at the end.
func TestManyConnections(t *testing.T) {
	server := startServer(t, "127.0.0.1:0", startEcho(t))
	addr, client := startClient(t, server.conn.LocalAddr().String())
	echoMany(t, addr, 20, 100_000)

	expectNoStreams(t, "mac_proxy", client.session)
	for _, s := range server.sessions {
		expectNoStreams(t, "home_agent", s)
	}
}

// Even if packets are lost, mixed up or delivered twice, the same data must arrive.
func TestBadNetwork(t *testing.T) {
	server := startServer(t, "127.0.0.1:0", startEcho(t))
	var dropped, doubled atomic.Int32
	bridge := startBridge(t, server.conn.LocalAddr().String(), func(packet.Type) []time.Duration {
		late := func() time.Duration { return time.Duration(rand.IntN(10)) * time.Millisecond }
		switch n := rand.IntN(100); {
		case n < 20:
			dropped.Add(1)
			return nil
		case n < 30:
			doubled.Add(1)
			return []time.Duration{late(), late()}
		default:
			return []time.Duration{late()}
		}
	})
	addr, client := startClient(t, bridge)
	echoMany(t, addr, 10, 4_000)
	t.Logf("%d packets lost, %d delivered twice", dropped.Load(), doubled.Load())
	if dropped.Load() == 0 || doubled.Load() == 0 {
		t.Error("the network was not bad, so this did not test anything")
	}

	expectNoStreams(t, "mac_proxy", client.session)
	for _, s := range server.sessions {
		expectNoStreams(t, "home_agent", s)
	}
}

// Even if the message that the connection ended (RESET) gets lost, the Mac side must not stay open.
func TestLostReset(t *testing.T) {
	target := startTCP(t, func(c *net.TCPConn) {
		c.Read(make([]byte, 1))
		c.SetLinger(0) // end with an error, not in the normal way
		c.Close()
	})
	server := startServer(t, "127.0.0.1:0", target)
	var lost atomic.Bool
	bridge := startBridge(t, server.conn.LocalAddr().String(), func(kind packet.Type) []time.Duration {
		if kind == packet.Reset && lost.CompareAndSwap(false, true) {
			return nil // only lose the first RESET
		}
		return []time.Duration{0}
	})
	addr, _ := startClient(t, bridge)

	expectClosed(t, addr, "x")
	if !lost.Load() {
		t.Error("no RESET was lost, so this did not test anything")
	}
}

// expectClosed connects to addr, sends msg and checks that the connection ends within 3 seconds.
func expectClosed(t *testing.T, addr, msg string) {
	c, err := net.Dial("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(c, msg)
	_, err = c.Read(make([]byte, 1))
	if ne, ok := err.(net.Error); err == nil || (ok && ne.Timeout()) {
		t.Errorf("the connection did not end: %v", err)
	}
}

// If it cannot connect to sshd, it must end right away and not wait.
func TestTargetDown(t *testing.T) {
	ln, _ := net.Listen("tcp4", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()

	server := startServer(t, "127.0.0.1:0", closed)
	addr, _ := startClient(t, server.conn.LocalAddr().String())
	expectClosed(t, addr, "")
}

// Even if the same OPEN arrives several times, it must connect to sshd only once. This also goes for
// an OPEN that arrives after the stream has ended.
func TestOpenOnce(t *testing.T) {
	var opened atomic.Int32
	target := startTCP(t, func(c *net.TCPConn) { opened.Add(1); io.Copy(io.Discard, c); c.Close() })
	server := startServer(t, "127.0.0.1:0", target)

	// Make and send the packets here instead of using mac_proxy.
	conn, err := net.Dial("udp4", server.conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ask := func(p packet.Packet, want packet.Type) {
		t.Helper()
		conn.Write(p.Encode())
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, packet.MaxSize)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := packet.Decode(buf[:n]); got == nil || got.Type != want {
			t.Fatalf("sent type %d and got %+v, want type %d", p.Type, got, want)
		}
	}

	ask(packet.Packet{Type: packet.Hello}, packet.HelloOK)
	ask(packet.Packet{Type: packet.Open, Stream: 1}, packet.Ack)
	ask(packet.Packet{Type: packet.Open, Stream: 1}, packet.Ack)
	conn.Write((&packet.Packet{Type: packet.Reset, Stream: 1}).Encode())
	for _, s := range server.sessions {
		expectNoStreams(t, "home_agent", s)
	}
	ask(packet.Packet{Type: packet.Open, Stream: 1}, packet.Reset)
	time.Sleep(100 * time.Millisecond)
	if n := opened.Load(); n != 1 {
		t.Errorf("connected to sshd %d times", n)
	}
}

// When home_agent restarts, mac_proxy must connect again by itself.
func TestServerRestart(t *testing.T) {
	target := startEcho(t)
	first := startServer(t, "127.0.0.1:0", target)
	listen := first.conn.LocalAddr().String()
	addr, _ := startClient(t, listen)
	if err := echo(addr, []byte("first")); err != nil {
		t.Fatal(err)
	}

	first.conn.Close()
	startServer(t, listen, target)

	echo(addr, []byte("this one may fail")) // this is when it notices the restart
	time.Sleep(200 * time.Millisecond)
	if err := echo(addr, []byte("again")); err != nil {
		t.Errorf("cannot connect after the restart: %v", err)
	}
}
