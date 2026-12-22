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

// 시험이 빨리 끝나도록 기다리는 시간을 줄인다.
func init() {
	lingerTime = time.Second
	askWhenQuiet = 500 * time.Millisecond
}

// startTCP는 sshd 대신 쓰는 서버다. 접속이 올 때마다 handle을 부른다.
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

// startEcho는 받은 내용을 그대로 돌려주는 서버다.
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

// startClient는 mac_proxy처럼 TCP를 기다리고 그 주소를 돌려준다.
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

// startBridge는 두 프로그램 사이에 끼우는 다리다. 지나가는 패킷마다 plan을 불러서
// 돌려받은 시간 뒤에 전달한다. 빈 목록이면 버리고, 시간이 2개면 두 번 전달한다.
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

// echo는 보낸 내용이 그대로 돌아오는지 확인한다.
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
		return fmt.Errorf("%d바이트를 보냈는데 받은 %d바이트가 다름", len(msg), len(got))
	}
	return nil
}

func echoMany(t *testing.T, addr string, count, size int) {
	var wg sync.WaitGroup
	for i := range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			msg := bytes.Repeat([]byte(fmt.Sprintf("연결 %d ", i)), size/10)
			if err := echo(addr, msg); err != nil {
				t.Errorf("연결 %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
}

// expectNoStreams는 끝난 연결이 잠시 뒤에 모두 지워지는지 확인한다.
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
	t.Errorf("%s에 연결 %d개가 남음", name, left)
}

// 여러 연결을 동시에 써도 서로 섞이지 않고, 끝나면 지워져야 한다.
func TestManyConnections(t *testing.T) {
	server := startServer(t, "127.0.0.1:0", startEcho(t))
	addr, client := startClient(t, server.conn.LocalAddr().String())
	echoMany(t, addr, 20, 100_000)

	expectNoStreams(t, "mac_proxy", client.session)
	for _, s := range server.sessions {
		expectNoStreams(t, "home_agent", s)
	}
}

// 패킷을 버리고, 순서를 섞고, 두 번 전달해도 내용이 그대로 도착해야 한다.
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
	t.Logf("버린 패킷 %d개, 두 번 전달한 패킷 %d개", dropped.Load(), doubled.Load())
	if dropped.Load() == 0 || doubled.Load() == 0 {
		t.Error("네트워크가 나쁘지 않았음. 시험이 제대로 되지 않음")
	}

	expectNoStreams(t, "mac_proxy", client.session)
	for _, s := range server.sessions {
		expectNoStreams(t, "home_agent", s)
	}
}

// 끊었다는 알림(RESET)이 사라져도 맥북 쪽 연결이 영원히 남으면 안 된다.
func TestLostReset(t *testing.T) {
	target := startTCP(t, func(c *net.TCPConn) {
		c.Read(make([]byte, 1))
		c.SetLinger(0) // 정상 종료가 아니라 오류로 끊는다
		c.Close()
	})
	server := startServer(t, "127.0.0.1:0", target)
	var lost atomic.Bool
	bridge := startBridge(t, server.conn.LocalAddr().String(), func(kind packet.Type) []time.Duration {
		if kind == packet.Reset && lost.CompareAndSwap(false, true) {
			return nil // 첫 RESET만 버린다
		}
		return []time.Duration{0}
	})
	addr, _ := startClient(t, bridge)

	expectClosed(t, addr, "x")
	if !lost.Load() {
		t.Error("RESET이 사라진 적이 없음. 시험이 제대로 되지 않음")
	}
}

// expectClosed는 addr에 접속해서 msg를 보내면 3초 안에 연결이 끊기는지 확인한다.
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
		t.Errorf("연결이 끊기지 않음: %v", err)
	}
}

// sshd에 접속할 수 없으면 기다리지 않고 바로 끊어야 한다.
func TestTargetDown(t *testing.T) {
	ln, _ := net.Listen("tcp4", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()

	server := startServer(t, "127.0.0.1:0", closed)
	addr, _ := startClient(t, server.conn.LocalAddr().String())
	expectClosed(t, addr, "")
}

// 같은 OPEN이 여러 번 와도 sshd에는 한 번만 접속해야 한다. 연결이 끝난 뒤에 와도 마찬가지다.
func TestOpenOnce(t *testing.T) {
	var opened atomic.Int32
	target := startTCP(t, func(c *net.TCPConn) { opened.Add(1); io.Copy(io.Discard, c); c.Close() })
	server := startServer(t, "127.0.0.1:0", target)

	// mac_proxy 대신 패킷을 직접 만들어 보낸다.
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
			t.Fatalf("종류 %d을 보냈더니 %+v가 옴. 기대한 종류는 %d", p.Type, got, want)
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
		t.Errorf("sshd에 %d번 접속함", n)
	}
}

// home_agent를 껐다 켜도 mac_proxy가 알아서 다시 연결해야 한다.
func TestServerRestart(t *testing.T) {
	target := startEcho(t)
	first := startServer(t, "127.0.0.1:0", target)
	listen := first.conn.LocalAddr().String()
	addr, _ := startClient(t, listen)
	if err := echo(addr, []byte("처음")); err != nil {
		t.Fatal(err)
	}

	first.conn.Close()
	startServer(t, listen, target)

	echo(addr, []byte("이 연결은 끊겨도 된다")) // 이때 재시작된 것을 알게 된다
	time.Sleep(200 * time.Millisecond)
	if err := echo(addr, []byte("다시")); err != nil {
		t.Errorf("재시작 뒤 연결 실패: %v", err)
	}
}
