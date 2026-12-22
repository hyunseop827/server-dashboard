package packet

import (
	"bytes"
	"reflect"
	"testing"
)

// 만든 패킷을 다시 읽으면 처음과 같아야 한다.
func TestRoundTrip(t *testing.T) {
	packets := []Packet{
		{Type: Hello, Session: 7, Number: 1},
		{Type: HelloOK, Session: 7, Number: 1},
		{Type: NoSession, Session: 7},
		{Type: Open, Session: 7, Number: 2, Stream: 1},
		{Type: Data, Session: 1<<64 - 1, Number: 3, Stream: 1, Seq: 1, Data: []byte("ls\n")},
		{Type: Data, Session: 7, Number: 4, Stream: 1, Seq: 2, Data: bytes.Repeat([]byte{9}, MaxData)},
		{Type: Fin, Session: 7, Number: 5, Stream: 1, Seq: 3},
		{Type: Reset, Session: 7, Number: 6, Stream: 1, Reason: ReasonDialFailed},
		{Type: Ack, Session: 7, Number: 7, Stream: 1, Next: 4, Limit: 2052},
		{Type: Ack, Session: 7, Number: 8, Stream: 1, Next: 4, Limit: 2052, Got: []uint32{5, 7}},
		{Type: AckAsk, Session: 7, Number: 9, Stream: 1},
	}
	for _, want := range packets {
		got, err := Decode(want.Encode())
		if err != nil {
			t.Fatalf("종류 %d: %v", want.Type, err)
		}
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("종류 %d: 받은 것 %+v, 보낸 것 %+v", want.Type, *got, want)
		}
	}
}

// 문서에 적은 바이트 위치와 실제가 같아야 한다.
func TestLayout(t *testing.T) {
	p := Packet{Type: Data, Session: 0x0102030405060708, Number: 9, Stream: 1, Seq: 2, Data: []byte("ls")}
	want := []byte{
		1, 11, // 버전, 종류
		1, 2, 3, 4, 5, 6, 7, 8, // 세션 번호
		0, 0, 0, 0, 0, 0, 0, 9, // 패킷 번호
		0, 0, 0, 1, // 연결 번호
		0, 0, 0, 2, // seq
		'l', 's',
	}
	if got := p.Encode(); !bytes.Equal(got, want) {
		t.Errorf("받은 것 %v\n기대한 것 %v", got, want)
	}

	p = Packet{Type: Ack, Stream: 1, Next: 4, Limit: 2052, Got: []uint32{5, 7}}
	want = []byte{
		0, 0, 0, 1, // 연결 번호
		0, 0, 0, 4, // 다음에 필요한 seq
		0, 0, 8, 4, // 한도 (2052)
		0, 2, // 개수
		0, 0, 0, 5, 0, 0, 0, 7, // 먼저 받은 seq
	}
	if got := p.Encode()[HeaderSize:]; !bytes.Equal(got, want) {
		t.Errorf("받은 것 %v\n기대한 것 %v", got, want)
	}
}

// 이상한 데이터가 와도 프로그램이 죽으면 안 된다.
func FuzzDecode(f *testing.F) {
	f.Add([]byte{})
	f.Add((&Packet{Type: Data, Data: []byte("x")}).Encode())
	f.Add((&Packet{Type: Reset}).Encode())
	f.Add((&Packet{Type: Ack, Got: []uint32{5, 7}}).Encode())
	f.Add((&Packet{Type: AckAsk}).Encode())
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := Decode(b)
		if err == nil && !bytes.Equal(p.Encode(), b) {
			t.Errorf("다시 만든 패킷이 다름: %v", b)
		}
	})
}
