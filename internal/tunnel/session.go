// Package tunnel은 TCP 연결을 UDP 패킷으로 나르는 일을 한다.
//
//	sender.go    보내는 쪽 규칙: 번호 붙이기, 보관, 다시 보내기
//	receiver.go  받는 쪽 규칙: 순서 맞추기, ACK 만들기
//	stream.go    연결 하나: TCP, sender, receiver를 이어 줌
//	session.go   세션 하나와 그 안의 연결들
//	client.go    mac_proxy가 쓰는 부분
//	server.go    home_agent가 쓰는 부분
package tunnel

import (
	"log"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"

	"homeserver/internal/packet"
)

// DropPercent는 시험용이다. 보낼 패킷 100개 중 몇 개를 일부러 버릴지 정한다.
// 프로그램이 시작할 때 한 번만 정한다.
var DropPercent = 0

// Session은 맥북과 홈서버 사이의 세션 하나다. 그 안에 TCP 연결이 여러 개 있을 수 있다.
type Session struct {
	id   uint64
	conn *net.UDPConn

	mu      sync.Mutex // 아래 값들을 여러 고루틴이 동시에 바꾸지 못하게 막는다
	peer    netip.AddrPort
	number  uint64             // 마지막으로 쓴 패킷 번호
	streams map[uint32]*stream // 끝난 연결은 nil로 남는다
}

func newSession(conn *net.UDPConn, id uint64, peer netip.AddrPort) *Session {
	return &Session{id: id, conn: conn, peer: peer, streams: make(map[uint32]*stream)}
}

// send는 세션 번호와 패킷 번호를 채워서 상대에게 UDP로 보낸다.
func (s *Session) send(p packet.Packet) {
	s.mu.Lock()
	s.number++
	p.Session, p.Number = s.id, s.number
	peer := s.peer
	s.mu.Unlock()

	if rand.IntN(100) < DropPercent {
		return // 시험: 보낸 척하고 버린다. 인터넷에서 사라진 것과 같다
	}
	if _, err := s.conn.WriteToUDPAddrPort(p.Encode(), peer); err != nil {
		log.Printf("UDP 보내기 실패: %v", err)
	}
}

// addStream은 새 연결을 등록한다. 이미 쓴 번호면 nil을 돌려준다.
func (s *Session) addStream(id uint32) *stream {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, used := s.streams[id]; used {
		return nil
	}
	st := &stream{id: id, in: make(chan *packet.Packet, slots), done: make(chan struct{})}
	s.streams[id] = st
	return st
}

// removeStream은 연결을 잊는다. 번호는 nil로 남겨서, 늦게 온 OPEN이 연결을 또 열지 못하게 한다.
func (s *Session) removeStream(st *stream) {
	st.stop()
	s.mu.Lock()
	s.streams[st.id] = nil
	s.mu.Unlock()
}

func (s *Session) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.streams {
		if st != nil {
			st.stop()
		}
	}
}

// handle은 연결 번호가 있는 패킷을 그 연결에 넘긴다.
func (s *Session) handle(p *packet.Packet) {
	s.mu.Lock()
	st, known := s.streams[p.Stream]
	s.mu.Unlock()

	switch {
	case !known:
		// OPEN이 사라졌거나 아직 오는 중이다. 상대가 OPEN을 다시 보낼 때까지 무시한다.
	case st == nil && p.Type == packet.Reset:
		// RESET에는 RESET으로 답하지 않는다. 서로 끝없이 주고받게 된다.
	case st == nil: // 이미 끝난 연결
		s.send(packet.Packet{Type: packet.Reset, Stream: p.Stream, Reason: packet.ReasonUnknownStream})
	case p.Type == packet.Reset:
		log.Printf("연결 %d: 상대가 끊음 (이유 %d)", p.Stream, p.Reason)
		st.stop()
	default:
		select {
		case st.in <- p:
		default: // 너무 밀려서 버린다. ACK를 안 보냈으니 상대가 다시 보낸다
		}
	}
}

// receive는 UDP 패킷을 계속 받아서 규칙에 맞는 것만 handler에 넘긴다.
func receive(conn *net.UDPConn, handler func(*packet.Packet, netip.AddrPort)) error {
	conn.SetReadBuffer(4 << 20)
	buf := make([]byte, packet.MaxSize+1)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return err
		}
		if p, err := packet.Decode(buf[:n]); err == nil {
			handler(p, from)
		}
	}
}
