package tunnel

import (
	"io"
	"log"
	"net"
	"sync"
	"time"

	"homeserver/internal/packet"
)

// lingerTime은 끝난 연결을 기억해 두는 시간이다.
var lingerTime = 30 * time.Second

// stream은 TCP 연결 하나다. ssh 창 하나, scp 하나가 각각 stream 하나가 된다.
type stream struct {
	id   uint32
	in   chan *packet.Packet // 상대가 보낸 패킷이 차례를 기다리는 곳
	done chan struct{}       // 연결을 바로 끊어야 하면 닫힌다
	once sync.Once
}

func (st *stream) stop() { st.once.Do(func() { close(st.done) }) }

func (st *stream) stopped() bool {
	select {
	case <-st.done:
		return true
	default:
		return false
	}
}

// run은 연결 하나를 시작부터 끝까지 맡는다. opener는 연결을 먼저 연 쪽(mac_proxy)이면 true다.
//
//	TCP ─ readTCP ──▶ sender ───▶ UDP
//	TCP ◀─ writeTCP ─ receiver ◀─ UDP
//
// sender와 receiver는 이 함수만 바꾸므로 여러 고루틴이 동시에 건드릴 걱정이 없다.
func (s *Session) run(st *stream, tcp *net.TCPConn, opener bool) {
	defer s.removeStream(st)
	out, in := newSender(window, slots, time.Now()), newReceiver(slots)

	fromTCP := make(chan []byte)
	toTCP := make(chan *packet.Packet)
	go s.readTCP(st, tcp, fromTCP)
	go s.writeTCP(st, tcp, toTCP)

	send := func(p packet.Packet) {
		p.Stream = st.id
		s.send(p)
	}
	if opener {
		send(out.add(packet.Packet{Type: packet.Open}, time.Now()))
	}

	timer := time.NewTimer(0)
	for !st.stopped() && !(out.finished() && in.ended) {
		// select는 준비된 일 하나를 골라서 한다. 채널이 nil이면 그 일은 고르지 않는다.
		var read chan []byte
		if out.ready() { // 앞 조각의 ACK가 와야 다음 조각을 읽는다
			read = fromTCP
		}
		var write chan *packet.Packet
		var first *packet.Packet
		if len(in.queue) > 0 {
			write, first = toTCP, in.queue[0]
		}
		timer.Reset(out.sleep(time.Now()))

		select {
		case data, ok := <-read:
			p := packet.Packet{Type: packet.Data, Data: data}
			if !ok { // TCP 쪽에서 더 보낼 것이 없음
				p.Type = packet.Fin
			}
			send(out.add(p, time.Now()))

		case write <- first:
			if in.pop() {
				send(in.ack())
			}

		case p := <-st.in:
			switch p.Type {
			case packet.Ack:
				out.ack(p, time.Now())
			case packet.AckAsk:
				send(in.ack())
			default: // OPEN, DATA, FIN
				in.add(p)
				send(in.ack())
			}

		case <-timer.C:
			for _, p := range out.due(time.Now()) {
				if DropPercent > 0 && p.Type != packet.AckAsk {
					log.Printf("연결 %d: seq %d의 ACK가 안 와서 다시 보냄", st.id, p.Seq)
				}
				send(p)
			}

		case <-st.done:
		}
	}
	close(toTCP)
	tcp.Close()
	log.Printf("연결 %d: 끝 (조각 %d개 보냄, 다시 보낸 횟수 %d)", st.id, out.next, out.resent)

	// 우리의 마지막 ACK가 사라졌으면 상대가 FIN을 다시 보낸다. 거기에 답하려고 잠시 기억한다.
	forget := time.After(lingerTime)
	for !st.stopped() {
		select {
		case p := <-st.in:
			if p.Type != packet.Ack {
				send(in.ack())
			}
		case <-forget:
			return
		case <-st.done:
		}
	}
}

// readTCP는 TCP에서 읽은 내용을 조각으로 나눠 넘긴다. 다 읽으면 fromTCP를 닫는다.
func (s *Session) readTCP(st *stream, tcp *net.TCPConn, fromTCP chan<- []byte) {
	for {
		buf := make([]byte, packet.MaxData) // 다시 보낼 수도 있어서 조각마다 새로 만든다
		n, err := tcp.Read(buf)
		if n > 0 {
			select {
			case fromTCP <- buf[:n]:
			case <-st.done:
				return
			}
		}
		if err == io.EOF {
			close(fromTCP)
			return
		}
		if err != nil {
			s.fail(st)
			return
		}
	}
}

// writeTCP는 순서가 맞춰진 조각을 TCP에 쓴다.
func (s *Session) writeTCP(st *stream, tcp *net.TCPConn, toTCP <-chan *packet.Packet) {
	for p := range toTCP {
		switch p.Type {
		case packet.Data:
			if _, err := tcp.Write(p.Data); err != nil {
				s.fail(st)
				return
			}
		case packet.Fin: // 상대가 더 보낼 것이 없음
			tcp.CloseWrite()
			return
		}
	}
}

// fail은 TCP에 문제가 생겼을 때 상대에게 알리고 연결을 끊는다.
func (s *Session) fail(st *stream) {
	if st.stopped() {
		return // 이미 끊은 연결이라 알릴 필요가 없음
	}
	s.send(packet.Packet{Type: packet.Reset, Stream: st.id, Reason: packet.ReasonTCPError})
	st.stop()
}
