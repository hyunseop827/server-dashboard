// home_agent는 홈서버에서 켠다. UDP로 받은 내용을 sshd에 넘긴다.
// 3단계 전까지는 맥북에서 켜고, -target으로 홈서버의 sshd를 가리킨다.
package main

import (
	"flag"
	"log"

	"homeserver/internal/tunnel"
)

func main() {
	// 암호화를 넣기 전(5단계 전)에는 집 밖에서 닿는 주소를 넣지 않는다.
	listen := flag.String("listen", "127.0.0.1:9000", "UDP를 기다릴 주소")
	target := flag.String("target", "127.0.0.1:22", "접속할 sshd 주소")
	flag.IntVar(&tunnel.DropPercent, "drop", 0, "시험용: 보낼 패킷 중 일부러 버릴 비율(%)")
	flag.Parse()

	server, err := tunnel.NewServer(*listen, *target)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%s에서 UDP를 기다리는 중. 연결이 오면 %s로 넘김", *listen, *target)
	log.Fatal(server.Serve())
}
