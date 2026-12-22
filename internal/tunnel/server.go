package tunnel

import (
	"log"
	"net"
	"net/netip"
	"sync"
	"time"

	"homeserver/internal/packet"
)

// Server is the home_agent side. It passes connections that arrive over UDP to target (sshd).
type Server struct {
	conn   *net.UDPConn
	target string // where to connect. This is never read from a packet

	mu       sync.Mutex
	sessions map[uint64]*Session
}

// NewServer waits for UDP on listen. When a connection arrives, it connects to target.
func NewServer(listen, target string) (*Server, error) {
	addr, err := net.ResolveUDPAddr("udp4", listen)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return nil, err
	}
	return &Server{conn: conn, target: target, sessions: make(map[uint64]*Session)}, nil
}

func (s *Server) Serve() error { return receive(s.conn, s.handle) }

func (s *Server) handle(p *packet.Packet, from netip.AddrPort) {
	s.mu.Lock()
	session := s.sessions[p.Session]
	if session == nil && p.Type == packet.Hello {
		session = newSession(s.conn, p.Session, from)
		s.sessions[p.Session] = session
		log.Printf("new session (%s)", from)
	}
	s.mu.Unlock()

	if session == nil {
		reply := packet.Packet{Type: packet.NoSession, Session: p.Session}
		s.conn.WriteToUDPAddrPort(reply.Encode(), from)
		return
	}

	switch p.Type {
	case packet.Hello:
		session.send(packet.Packet{Type: packet.HelloOK})
	case packet.Open:
		if st := session.addStream(p.Stream); st != nil {
			go s.open(session, st)
		}
		session.handle(p) // OPEN is a piece too (seq 0), so it needs an ACK
	case packet.Data, packet.Fin, packet.Ack, packet.AckAsk, packet.Reset:
		session.handle(p)
	}
}

// open connects to sshd and passes the data on. Packets that arrive meanwhile wait in st.in.
func (s *Server) open(session *Session, st *stream) {
	tcp, err := net.DialTimeout("tcp", s.target, 5*time.Second)
	if err != nil {
		log.Printf("stream %d: cannot connect to %s: %v", st.id, s.target, err)
		session.send(packet.Packet{Type: packet.Reset, Stream: st.id, Reason: packet.ReasonDialFailed})
		session.removeStream(st)
		return
	}
	log.Printf("stream %d: connected to %s", st.id, s.target)
	session.run(st, tcp.(*net.TCPConn), false)
}
