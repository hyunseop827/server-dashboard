package tunnel

import (
	"crypto/rand"
	"encoding/binary"
	"log"
	"net"
	"net/netip"
	"sync"
	"time"

	"homeserver/internal/packet"
)

// Client is the mac_proxy side. It makes a session and sends TCP connections through it.
type Client struct {
	conn   *net.UDPConn
	server netip.AddrPort

	mu         sync.Mutex
	session    *Session
	ready      chan struct{} // closed when the home server answers with HELLO_OK
	nextStream uint32
}

// NewClient starts to make a session with server (for example 127.0.0.1:9000).
func NewClient(server string) (*Client, error) {
	addr, err := net.ResolveUDPAddr("udp4", server)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", nil) // opens any free port
	if err != nil {
		return nil, err
	}
	a := addr.AddrPort()
	c := &Client{conn: conn, server: netip.AddrPortFrom(a.Addr().Unmap(), a.Port())}
	c.connect()
	go receive(conn, c.handle)
	return c, nil
}

// connect makes a new session number and sends HELLO every 0.5 seconds until there is an answer.
func (c *Client) connect() {
	var id [8]byte
	rand.Read(id[:])
	session := newSession(c.conn, binary.BigEndian.Uint64(id[:]), c.server)
	ready := make(chan struct{})

	c.mu.Lock()
	c.session, c.ready, c.nextStream = session, ready, 1
	c.mu.Unlock()

	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			session.send(packet.Packet{Type: packet.Hello})
			select {
			case <-ready:
				return
			case <-ticker.C:
			}
		}
	}()
}

// handle handles packets from the home server.
func (c *Client) handle(p *packet.Packet, _ netip.AddrPort) {
	c.mu.Lock()
	session, ready := c.session, c.ready
	c.mu.Unlock()
	if p.Session != session.id {
		return // a packet of an old session
	}

	switch p.Type {
	case packet.HelloOK:
		select {
		case <-ready: // already connected
		default:
			log.Printf("connected to the home server (%s)", c.server)
			close(ready)
		}
	case packet.NoSession: // home_agent was restarted
		log.Print("the home server does not know this session, connecting again")
		session.closeAll()
		c.connect()
	case packet.Data, packet.Fin, packet.Ack, packet.AckAsk, packet.Reset:
		session.handle(p)
	}
}

// Serve waits for TCP connections and carries each one to the home server.
func (c *Client) Serve(ln *net.TCPListener) error {
	for {
		tcp, err := ln.AcceptTCP()
		if err != nil {
			return err
		}
		go c.open(tcp)
	}
}

func (c *Client) open(tcp *net.TCPConn) {
	c.mu.Lock()
	ready := c.ready
	c.mu.Unlock()

	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		log.Print("no answer from the home server, closing the connection. Is home_agent running?")
		tcp.Close()
		return
	}

	c.mu.Lock()
	session, id := c.session, c.nextStream
	c.nextStream++
	c.mu.Unlock()

	st := session.addStream(id)
	log.Printf("stream %d: start", id)
	session.run(st, tcp, true)
}
