// Package packet은 UDP에 넣을 패킷을 만들고 읽는다.
// 규칙은 docs/02-protocol.md에 있다. 두 프로그램이 이 코드를 같이 쓴다.
package packet

import (
	"encoding/binary"
	"errors"
)

const (
	Version    = 1    // 규칙이 바뀌면 올린다
	HeaderSize = 18   // 버전 1 + 종류 1 + 세션 번호 8 + 패킷 번호 8
	MaxData    = 1150 // 데이터 한 조각의 최대 크기
	MaxSize    = 1200 // UDP 내용 전체의 최대 크기
	MaxGot     = 64   // ACK 하나에 적을 수 있는 "먼저 받은 seq"의 최대 개수
)

// Type은 패킷의 종류다.
type Type byte

const (
	Hello     Type = 1
	HelloOK   Type = 2
	NoSession Type = 3
	Open      Type = 10
	Data      Type = 11
	Fin       Type = 12
	Ack       Type = 13
	Reset     Type = 14
	AckAsk    Type = 15
)

// RESET을 보낸 이유
const (
	ReasonDialFailed    byte = 1 // sshd에 접속하지 못함
	ReasonTCPError      byte = 2 // TCP 오류
	ReasonUnknownStream byte = 3 // 이미 끝나서 잊은 연결 번호
)

// Packet은 패킷 하나를 풀어 놓은 모습이다.
// 종류에 따라 쓰지 않는 칸은 0이다.
type Packet struct {
	Type    Type
	Session uint64 // 세션 번호
	Number  uint64 // 패킷 번호
	Stream  uint32 // 연결 번호 (OPEN부터 ACK_ASK까지)
	Seq     uint32 // 조각의 순서 (OPEN, DATA, FIN)
	Data    []byte // 데이터 (DATA)
	Reason  byte   // RESET을 보낸 이유

	// ACK에만 쓴다.
	Next  uint32   // 다음에 필요한 seq. 이보다 앞은 다 받았다
	Limit uint32   // 이 seq부터는 아직 보내면 안 된다
	Got   []uint32 // Next는 못 받았는데 먼저 도착한 뒤 번호들
}

var ErrInvalid = errors.New("규칙에 맞지 않는 패킷")

// Encode는 패킷을 UDP로 보낼 바이트로 바꾼다.
func (p *Packet) Encode() []byte {
	b := make([]byte, 0, HeaderSize+8+len(p.Data))
	b = append(b, Version, byte(p.Type))
	b = binary.BigEndian.AppendUint64(b, p.Session)
	b = binary.BigEndian.AppendUint64(b, p.Number)

	switch p.Type {
	case Open, Data, Fin:
		b = binary.BigEndian.AppendUint32(b, p.Stream)
		b = binary.BigEndian.AppendUint32(b, p.Seq)
		b = append(b, p.Data...)
	case Ack:
		b = binary.BigEndian.AppendUint32(b, p.Stream)
		b = binary.BigEndian.AppendUint32(b, p.Next)
		b = binary.BigEndian.AppendUint32(b, p.Limit)
		b = binary.BigEndian.AppendUint16(b, uint16(len(p.Got)))
		for _, seq := range p.Got {
			b = binary.BigEndian.AppendUint32(b, seq)
		}
	case AckAsk:
		b = binary.BigEndian.AppendUint32(b, p.Stream)
	case Reset:
		b = binary.BigEndian.AppendUint32(b, p.Stream)
		b = append(b, p.Reason)
	}
	return b
}

// Decode는 UDP로 받은 바이트를 패킷으로 바꾼다.
// 밖에서 온 데이터는 믿을 수 없으므로 읽기 전에 길이를 모두 확인한다.
func Decode(b []byte) (*Packet, error) {
	if len(b) < HeaderSize || len(b) > MaxSize || b[0] != Version {
		return nil, ErrInvalid
	}
	p := &Packet{
		Type:    Type(b[1]),
		Session: binary.BigEndian.Uint64(b[2:10]),
		Number:  binary.BigEndian.Uint64(b[10:18]),
	}
	body := b[HeaderSize:]

	switch p.Type {
	case Hello, HelloOK, NoSession:
		if len(body) != 0 {
			return nil, ErrInvalid
		}
	case Open, Data, Fin:
		if len(body) < 8 {
			return nil, ErrInvalid
		}
		p.Stream = binary.BigEndian.Uint32(body[0:4])
		p.Seq = binary.BigEndian.Uint32(body[4:8])
		data := body[8:]
		if p.Type == Data && (len(data) == 0 || len(data) > MaxData) {
			return nil, ErrInvalid
		}
		if p.Type != Data && len(data) != 0 {
			return nil, ErrInvalid
		}
		if p.Type == Open && p.Seq != 0 { // OPEN은 항상 첫 조각이다
			return nil, ErrInvalid
		}
		// 받은 버퍼는 다음 패킷에 다시 쓰이므로 복사해 둔다.
		p.Data = append([]byte(nil), data...)
	case Ack:
		if len(body) < 14 {
			return nil, ErrInvalid
		}
		p.Stream = binary.BigEndian.Uint32(body[0:4])
		p.Next = binary.BigEndian.Uint32(body[4:8])
		p.Limit = binary.BigEndian.Uint32(body[8:12])
		count := int(binary.BigEndian.Uint16(body[12:14]))
		list := body[14:]
		if count > MaxGot || len(list) != count*4 {
			return nil, ErrInvalid
		}
		for i := range count {
			p.Got = append(p.Got, binary.BigEndian.Uint32(list[i*4:]))
		}
	case AckAsk:
		if len(body) != 4 {
			return nil, ErrInvalid
		}
		p.Stream = binary.BigEndian.Uint32(body)
	case Reset:
		if len(body) != 5 {
			return nil, ErrInvalid
		}
		p.Stream = binary.BigEndian.Uint32(body[0:4])
		p.Reason = body[4]
	default:
		return nil, ErrInvalid
	}
	return p, nil
}
