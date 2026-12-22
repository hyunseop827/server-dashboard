package tunnel

import (
	"slices"
	"time"

	"homeserver/internal/packet"
)

// window는 ACK 없이 보내 둘 수 있는 조각 수다. 2단계에서는 하나 보내고 답을 기다린다.
const window = 1

const (
	firstTimeout = time.Second            // 왕복 시간을 아직 모를 때 ACK를 기다리는 시간
	minTimeout   = 200 * time.Millisecond // 네트워크가 빨라도 이만큼은 기다린다
	maxTimeout   = 3 * time.Second        // 네트워크가 느려도 이보다 오래 기다리지 않는다

	askWhenFull = 500 * time.Millisecond // 상대의 보관함이 꽉 차서 못 보낼 때 ACK_ASK 간격
)

// askWhenQuiet은 평소의 ACK_ASK 간격이다. 상대가 이 연결을 아직 기억하는지 확인한다.
var askWhenQuiet = time.Minute

// sender는 보내는 쪽 규칙이다. 보낸 조각을 보관했다가, 제때 ACK가 안 오면 다시 보낸다.
// 네트워크와 시계를 직접 쓰지 않으므로 따로 떼어서 시험할 수 있다.
type sender struct {
	window  int
	next    uint32    // 다음 조각에 붙일 seq
	limit   uint32    // 이 seq부터는 아직 보내면 안 된다. 상대가 ACK로 알려 준다
	waiting []*piece  // 보냈지만 ACK를 못 받은 조각
	ended   bool      // FIN까지 보냈다
	asked   time.Time // 마지막으로 ACK_ASK를 보낸 때
	resent  int       // 다시 보낸 횟수

	timeout    time.Duration // ACK를 기다리는 시간. 왕복 시간에 맞춰 바뀐다
	rtt, swing time.Duration // 왕복 시간의 평균, 평균에서 벗어나는 정도
}

// piece는 ACK를 기다리는 조각 하나다.
type piece struct {
	packet  packet.Packet
	sentAt  time.Time
	timeout time.Duration // 이만큼 지나도 ACK가 없으면 다시 보낸다
	again   bool          // 다시 보낸 적이 있다
}

func newSender(window int, limit uint32, now time.Time) *sender {
	return &sender{window: window, limit: limit, asked: now, timeout: firstTimeout}
}

// ready는 새 조각을 보내도 되는지 알려 준다.
func (s *sender) ready() bool {
	return !s.ended && len(s.waiting) < s.window && s.next < s.limit
}

// finished는 FIN까지 상대가 다 받았는지 알려 준다.
func (s *sender) finished() bool { return s.ended && len(s.waiting) == 0 }

// add는 새 조각에 번호를 붙이고 보관한다. 돌려받은 패킷을 보내면 된다.
func (s *sender) add(p packet.Packet, now time.Time) packet.Packet {
	p.Seq = s.next
	s.next++
	s.ended = p.Type == packet.Fin
	s.waiting = append(s.waiting, &piece{packet: p, sentAt: now, timeout: s.timeout})
	return p
}

// ack는 상대가 받았다고 알려 준 조각을 보관함에서 뺀다.
func (s *sender) ack(p *packet.Packet, now time.Time) {
	s.limit = max(s.limit, p.Limit) // ACK도 순서가 바뀔 수 있어서 큰 값만 믿는다

	var left []*piece
	for _, w := range s.waiting {
		seq := w.packet.Seq
		if seq >= p.Next && !slices.Contains(p.Got, seq) {
			left = append(left, w)
			continue
		}
		// 다시 보낸 조각은 어느 쪽에 온 답인지 알 수 없어서 시간을 재지 않는다.
		if !w.again {
			s.measure(now.Sub(w.sentAt))
		}
	}
	s.waiting = left
}

// measure는 새로 잰 왕복 시간으로 기다리는 시간을 맞춘다. TCP와 같은 계산이다 (RFC 6298).
func (s *sender) measure(rtt time.Duration) {
	if s.rtt == 0 {
		s.rtt, s.swing = rtt, rtt/2
	} else {
		s.swing = (3*s.swing + (s.rtt - rtt).Abs()) / 4
		s.rtt = (7*s.rtt + rtt) / 8
	}
	s.timeout = min(max(s.rtt+4*s.swing, minTimeout), maxTimeout)
}

// due는 지금 보내야 하는 패킷을 돌려준다. ACK가 늦은 조각과 ACK_ASK다.
func (s *sender) due(now time.Time) []packet.Packet {
	var out []packet.Packet
	for _, w := range s.waiting {
		if now.Sub(w.sentAt) < w.timeout {
			continue
		}
		w.sentAt, w.again = now, true
		w.timeout = min(w.timeout*2, maxTimeout) // 또 사라지면 더 천천히 보낸다
		s.resent++
		out = append(out, w.packet)
	}
	if s.untilAsk(now) <= 0 {
		s.asked = now
		out = append(out, packet.Packet{Type: packet.AckAsk})
	}
	return out
}

// sleep은 due를 다시 불러야 할 때까지 남은 시간이다.
func (s *sender) sleep(now time.Time) time.Duration {
	left := s.untilAsk(now)
	for _, w := range s.waiting {
		left = min(left, w.timeout-now.Sub(w.sentAt))
	}
	return left
}

// untilAsk는 ACK_ASK를 보낼 때까지 남은 시간이다.
func (s *sender) untilAsk(now time.Time) time.Duration {
	every := askWhenQuiet
	if len(s.waiting) > 0 {
		return every // 다시 보내는 조각이 확인을 대신하므로 따로 묻지 않는다
	}
	if !s.ended && s.next >= s.limit {
		every = askWhenFull
	}
	return every - now.Sub(s.asked)
}
