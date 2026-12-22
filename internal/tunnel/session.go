// Package tunnel carries TCP connections in UDP packets.
//
//	sender.go    rules of the sending side: number, keep, send again
//	receiver.go  rules of the receiving side: put in order, make ACKs
//	stream.go    one stream: connects TCP, sender and receiver
//	session.go   one session and the streams in it
//	client.go    the part that mac_proxy uses
//	server.go    the part that home_agent uses
package tunnel

import (
	"log"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"

	"homeserver/internal/packet"
)

// DropPercent is for tests. It is how many of 100 packets to drop on purpose.
// It is only set once, when the program starts.
var DropPercent = 0

// Session is one session between the Mac and the home server. It can have many TCP connections.
type Session struct {
	id   uint64
	conn *net.UDPConn

	mu      sync.Mutex // stops several goroutines from changing the values below at the same time
	peer    netip.AddrPort
	number  uint64             // the last packet number that was used
	streams map[uint32]*stream // streams that ended stay as nil
}

func newSession(conn *net.UDPConn, id uint64, peer netip.AddrPort) *Session {
	return &Session{id: id, conn: conn, peer: peer, streams: make(map[uint32]*stream)}
}

// send fills in the session number and the packet number and sends the packet over UDP.
func (s *Session) send(p packet.Packet) {
	s.mu.Lock()
	s.number++
	p.Session, p.Number = s.id, s.number
	peer := s.peer
	s.mu.Unlock()

	if rand.IntN(100) < DropPercent {
		return // test: act as if it was sent. The same as getting lost on the internet
	}
	if _, err := s.conn.WriteToUDPAddrPort(p.Encode(), peer); err != nil {
		log.Printf("cannot send UDP: %v", err)
	}
}

// addStream adds a new stream. It returns nil if the number was used before.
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

// removeStream forgets a stream. Its number stays as nil, so that a late OPEN cannot open it again.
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

// handle passes a packet to the stream that it belongs to.
func (s *Session) handle(p *packet.Packet) {
	s.mu.Lock()
	st, known := s.streams[p.Stream]
	s.mu.Unlock()

	switch {
	case !known:
		// The OPEN got lost or is still on its way. Ignore this until the other side sends OPEN again.
	case st == nil && p.Type == packet.Reset:
		// Do not answer a RESET with a RESET. The two sides would never stop.
	case st == nil: // the stream has already ended
		s.send(packet.Packet{Type: packet.Reset, Stream: p.Stream, Reason: packet.ReasonUnknownStream})
	case p.Type == packet.Reset:
		log.Printf("stream %d: the other side closed it (reason %d)", p.Stream, p.Reason)
		st.stop()
	default:
		select {
		case st.in <- p:
		default: // too much is waiting, so drop it. Without an ACK the other side sends it again
		}
	}
}

// receive keeps reading UDP packets and passes the ones that follow the rules to handler.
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
