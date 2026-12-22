// mac_proxy runs on the Mac. When ssh connects, it sends the data to home_agent over UDP.
package main

import (
	"flag"
	"log"
	"net"

	"homeserver/internal/tunnel"
)

func main() {
	port := flag.Int("port", 2222, "port on the Mac that ssh connects to")
	server := flag.String("server", "127.0.0.1:9000", "UDP address of home_agent")
	flag.IntVar(&tunnel.DropPercent, "drop", 0, "for tests: how many packets to drop on purpose (%)")
	flag.Parse()

	// Only accept connections from 127.0.0.1. Other devices on the same Wi-Fi cannot connect.
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: *port})
	if err != nil {
		log.Fatal(err)
	}
	client, err := tunnel.NewClient(*server)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("waiting for ssh: ssh -p %d hyunseop@127.0.0.1", *port)
	log.Fatal(client.Serve(ln))
}
