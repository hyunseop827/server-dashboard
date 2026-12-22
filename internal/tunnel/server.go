package tunnel

import (
	"log"
	"net"
	"net/netip"
	"sync"
	"time"

	"homeserver/internal/packet"
)

// Server는 home_agent 쪽이다. UDP로 받은 연결을 target(sshd)으로 이어 준다.
type Server struct {
	conn   *net.UDPConn
	target string // 접속할 곳. 패킷으로는 절대 받지 않는다

	mu       sync.Mutex
	sessions map[uint64]*Session
}

// NewServer는 listen에서 UDP를 기다린다. 연결이 오면 target에 접속한다.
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
		log.Printf("새 세션 (%s)", from)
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
		session.handle(p) // OPEN도 seq 0인 조각이라 ACK를 보내야 한다
	case packet.Data, packet.Fin, packet.Ack, packet.AckAsk, packet.Reset:
		session.handle(p)
	}
}

// open은 sshd에 접속해서 연결을 이어 준다. 접속하는 동안 온 패킷은 st.in에서 기다린다.
func (s *Server) open(session *Session, st *stream) {
	tcp, err := net.DialTimeout("tcp", s.target, 5*time.Second)
	if err != nil {
		log.Printf("연결 %d: %s에 접속 실패: %v", st.id, s.target, err)
		session.send(packet.Packet{Type: packet.Reset, Stream: st.id, Reason: packet.ReasonDialFailed})
		session.removeStream(st)
		return
	}
	log.Printf("연결 %d: %s에 접속함", st.id, s.target)
	session.run(st, tcp.(*net.TCPConn), false)
}
