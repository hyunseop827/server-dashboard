package tunnel

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"homeserver/internal/packet"
)

// side는 가짜 네트워크 양쪽 중 한쪽이다. TCP 대신 toSend와 got을 쓴다.
type side struct {
	out    *sender
	in     *receiver
	toSend []byte
	got    []byte
}

type fakeNetwork struct {
	loss   float64 // 버릴 확률
	window int
	slots  uint32
	read   int // 받는 프로그램이 5ms마다 읽는 조각 수. 작을수록 느린 프로그램
}

// run은 가짜 시계로 양쪽이 통신을 마칠 때까지 돌린다. sender와 receiver의 규칙만 시험한다.
func (n fakeNetwork) run(seed uint64) error {
	rnd := rand.New(rand.NewPCG(seed, 1))
	random := func(size int) []byte {
		b := make([]byte, size)
		for i := range b {
			b[i] = byte(rnd.Uint32())
		}
		return b
	}
	start := time.Unix(0, 0)
	now := start

	var sides [2]*side
	for i, size := range []int{60_000, 20_000} {
		sides[i] = &side{out: newSender(n.window, n.slots, now), in: newReceiver(n.slots), toSend: random(size)}
	}
	want := [2][]byte{sides[1].toSend, sides[0].toSend}

	// 날아가는 패킷. 도착 시각이 제각각이라 순서가 섞인다.
	type flying struct {
		at time.Time
		to int
		p  *packet.Packet
	}
	var air []flying
	send := func(from int, p packet.Packet) {
		times := 1
		if rnd.Float64() < 0.05 { // 가끔 두 번 도착한다
			times = 2
		}
		for range times {
			if rnd.Float64() < n.loss {
				continue
			}
			decoded, err := packet.Decode(p.Encode())
			if err != nil {
				panic(err)
			}
			delay := 15*time.Millisecond + time.Duration(rnd.IntN(30))*time.Millisecond
			air = append(air, flying{now.Add(delay), 1 - from, decoded})
		}
	}

	send(0, sides[0].out.add(packet.Packet{Type: packet.Open}, now))
	for now.Sub(start) < time.Hour {
		var still []flying
		for _, f := range air {
			if f.at.After(now) {
				still = append(still, f)
			}
		}
		arrived := air
		air = still
		for _, f := range arrived {
			if f.at.After(now) {
				continue
			}
			s := sides[f.to]
			switch f.p.Type {
			case packet.Ack:
				s.out.ack(f.p, now)
			case packet.AckAsk:
				send(f.to, s.in.ack())
			default:
				s.in.add(f.p)
				send(f.to, s.in.ack())
			}
		}

		finished := true
		for i, s := range sides {
			for s.out.ready() {
				size := min(len(s.toSend), packet.MaxData)
				p := packet.Packet{Type: packet.Data, Data: s.toSend[:size]}
				if size == 0 {
					p.Type = packet.Fin
				}
				s.toSend = s.toSend[size:]
				send(i, s.out.add(p, now))
			}
			for range n.read {
				if len(s.in.queue) == 0 {
					break
				}
				s.got = append(s.got, s.in.queue[0].Data...)
				if s.in.pop() {
					send(i, s.in.ack())
				}
			}
			if s.out.sleep(now) <= 0 {
				for _, p := range s.out.due(now) {
					send(i, p)
				}
			}
			if held := len(s.in.early) + len(s.in.queue); held > int(n.slots) {
				return fmt.Errorf("보관함은 %d칸인데 %d개를 보관함", n.slots, held)
			}
			finished = finished && s.out.finished() && s.in.ended
		}
		if finished {
			for i, s := range sides {
				if !bytes.Equal(s.got, want[i]) {
					return fmt.Errorf("%d번 쪽이 받은 내용이 다름 (%d바이트, 원래 %d바이트)", i, len(s.got), len(want[i]))
				}
			}
			return nil
		}
		now = now.Add(5 * time.Millisecond)
	}
	return fmt.Errorf("한 시간이 지나도 끝나지 않음")
}

// 패킷을 버리고, 순서를 섞고, 두 번 보내도 내용이 그대로 도착해야 한다.
func TestRules(t *testing.T) {
	for _, loss := range []float64{0, 0.1, 0.4} {
		for _, window := range []int{1, 32, 200} { // 1보다 큰 값은 4단계에서 쓴다
			for _, slots := range []uint32{8, 2048} { // 8이면 보관함이 자주 꽉 찬다
				for _, read := range []int{1, 50} {
					n := fakeNetwork{loss, window, slots, read}
					t.Run(fmt.Sprintf("%+v", n), func(t *testing.T) {
						t.Parallel()
						for seed := range uint64(5) {
							if err := n.run(seed); err != nil {
								t.Errorf("seed %d: %v", seed, err)
							}
						}
					})
				}
			}
		}
	}
}

// 답이 없으면 기다리는 시간이 2배씩 늘고, 3초를 넘지 않아야 한다.
func TestResendTimes(t *testing.T) {
	start := time.Unix(0, 0)
	s := newSender(1, slots, start)
	s.add(packet.Packet{Type: packet.Data, Data: []byte("ls")}, start)

	var times []time.Duration
	for now := start; len(times) < 5; now = now.Add(s.sleep(now)) {
		for _, p := range s.due(now) {
			if p.Type == packet.Data {
				times = append(times, now.Sub(start))
			}
		}
	}
	want := []time.Duration{1 * time.Second, 3 * time.Second, 6 * time.Second, 9 * time.Second, 12 * time.Second}
	if fmt.Sprint(times) != fmt.Sprint(want) {
		t.Errorf("다시 보낸 때 %v, 기대한 때 %v", times, want)
	}
}
