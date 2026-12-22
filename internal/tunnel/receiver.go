package tunnel

import (
	"maps"
	"slices"

	"homeserver/internal/packet"
)

// slots는 연결 하나가 보관할 수 있는 조각 수다.
const slots = 2048

// receiver는 받는 쪽 규칙이다. 뒤죽박죽 도착한 조각을 seq 순서로 세운다.
// sender처럼 네트워크를 직접 쓰지 않는다.
type receiver struct {
	slots uint32
	next  uint32                    // 다음에 필요한 seq
	early map[uint32]*packet.Packet // 먼저 도착해서 앞 번호를 기다리는 조각
	queue []*packet.Packet          // 순서가 맞아서 TCP에 쓰기만 하면 되는 조각
	told  uint32                    // 상대에게 마지막으로 알린 한도
	ended bool                      // FIN까지 TCP에 넘겼다
}

func newReceiver(slots uint32) *receiver {
	return &receiver{slots: slots, told: slots, early: make(map[uint32]*packet.Packet)}
}

// limit은 받을 수 있는 한도다. TCP에 넘긴 만큼 칸이 비어서 늘어난다.
func (r *receiver) limit() uint32 { return r.next - uint32(len(r.queue)) + r.slots }

// add는 받은 조각을 제자리에 넣는다.
func (r *receiver) add(p *packet.Packet) {
	if p.Seq < r.next || p.Seq >= r.limit() {
		return // 이미 받은 조각이거나, 보관할 칸이 없다
	}
	r.early[p.Seq] = p
	for r.early[r.next] != nil { // 기다리던 번호부터 이어지는 만큼 줄을 세운다
		r.queue = append(r.queue, r.early[r.next])
		delete(r.early, r.next)
		r.next++
	}
}

// pop은 맨 앞 조각을 TCP에 넘긴 뒤에 부른다. 칸이 많이 비어서 상대에게 알려야 하면 true다.
func (r *receiver) pop() bool {
	if r.queue[0].Type == packet.Fin {
		r.ended = true
	}
	r.queue[0] = nil
	r.queue = r.queue[1:]
	return r.limit()-r.told >= r.slots/2
}

// ack는 지금까지 무엇을 받았는지 알리는 패킷이다.
func (r *receiver) ack() packet.Packet {
	r.told = r.limit()
	got := slices.Sorted(maps.Keys(r.early))
	return packet.Packet{Type: packet.Ack, Next: r.next, Limit: r.told, Got: got[:min(len(got), packet.MaxGot)]}
}
