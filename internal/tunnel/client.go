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

// Client는 mac_proxy 쪽이다. 세션을 만들고, 들어온 TCP 연결을 그 세션으로 보낸다.
type Client struct {
	conn   *net.UDPConn
	server netip.AddrPort

	mu         sync.Mutex
	session    *Session
	ready      chan struct{} // 홈서버가 HELLO_OK로 답하면 닫힌다
	nextStream uint32
}

// NewClient는 server(예: 127.0.0.1:9000)와 세션을 만들기 시작한다.
func NewClient(server string) (*Client, error) {
	addr, err := net.ResolveUDPAddr("udp4", server)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", nil) // 빈 포트를 하나 골라 연다
	if err != nil {
		return nil, err
	}
	a := addr.AddrPort()
	c := &Client{conn: conn, server: netip.AddrPortFrom(a.Addr().Unmap(), a.Port())}
	c.connect()
	go receive(conn, c.handle)
	return c, nil
}

// connect는 새 세션 번호를 만들고, 답이 올 때까지 HELLO를 0.5초마다 보낸다.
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

// handle은 홈서버에서 온 패킷을 처리한다.
func (c *Client) handle(p *packet.Packet, _ netip.AddrPort) {
	c.mu.Lock()
	session, ready := c.session, c.ready
	c.mu.Unlock()
	if p.Session != session.id {
		return // 예전 세션의 패킷
	}

	switch p.Type {
	case packet.HelloOK:
		select {
		case <-ready: // 이미 연결됨
		default:
			log.Printf("홈서버와 연결됨 (%s)", c.server)
			close(ready)
		}
	case packet.NoSession: // home_agent가 재시작됨
		log.Print("홈서버가 이 세션을 모름. 새로 연결함")
		session.closeAll()
		c.connect()
	case packet.Data, packet.Fin, packet.Ack, packet.AckAsk, packet.Reset:
		session.handle(p)
	}
}

// Serve는 TCP 연결을 기다렸다가, 들어올 때마다 홈서버로 이어 준다.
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
		log.Print("홈서버가 응답하지 않아서 연결을 닫음. home_agent가 켜져 있는지 확인할 것")
		tcp.Close()
		return
	}

	c.mu.Lock()
	session, id := c.session, c.nextStream
	c.nextStream++
	c.mu.Unlock()

	st := session.addStream(id)
	log.Printf("연결 %d: 시작", id)
	session.run(st, tcp, true)
}
