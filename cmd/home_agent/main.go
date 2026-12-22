// home_agent runs on the home server. It passes what arrives over UDP to sshd.
// Until step 3 it runs on the Mac, and -target points to sshd on the home server.
package main

import (
	"flag"
	"log"

	"homeserver/internal/tunnel"
)

func main() {
	// Until there is encryption (step 5), do not use an address that can be reached from outside.
	listen := flag.String("listen", "127.0.0.1:9000", "address to wait for UDP")
	target := flag.String("target", "127.0.0.1:22", "address of sshd")
	flag.IntVar(&tunnel.DropPercent, "drop", 0, "for tests: how many packets to drop on purpose (%)")
	flag.Parse()

	server, err := tunnel.NewServer(*listen, *target)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("waiting for UDP on %s, passing connections to %s", *listen, *target)
	log.Fatal(server.Serve())
}
