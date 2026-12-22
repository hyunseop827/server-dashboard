// mac_proxy는 맥북에서 켠다. ssh가 접속하면 그 내용을 UDP로 home_agent에 보낸다.
package main

import (
	"flag"
	"log"
	"net"

	"homeserver/internal/tunnel"
)

func main() {
	port := flag.Int("port", 2222, "ssh가 접속할 맥북 포트")
	server := flag.String("server", "127.0.0.1:9000", "home_agent의 UDP 주소")
	flag.IntVar(&tunnel.DropPercent, "drop", 0, "시험용: 보낼 패킷 중 일부러 버릴 비율(%)")
	flag.Parse()

	// 127.0.0.1에서만 기다린다. 같은 와이파이의 다른 기기는 접속할 수 없다.
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: *port})
	if err != nil {
		log.Fatal(err)
	}
	client, err := tunnel.NewClient(*server)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("ssh를 기다리는 중: ssh -p %d hyunseop@127.0.0.1", *port)
	log.Fatal(client.Serve(ln))
}
