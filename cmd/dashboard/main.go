// dashboard runs on the home server. It shows the state of the server in two places.
//
//   - Screen of the laptop: with -screen it draws on the current terminal as text. The keyboard
//     changes tabs, filters the processes and sends signals to them.
//   - Browser on the Mac: forward the port with SSH and open http://localhost:8080. This page only
//     shows things and cannot change anything.
//
// Normally systemd starts it at boot (systemd/dashboard.service).
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"server-dashboard/internal/screen"
	"server-dashboard/internal/status"
)

// The web folder is inside the program, so build again after changing the page.
//
//go:embed web
var web embed.FS

func main() {
	port := flag.Uint("port", 8080, "port of the web page, 0 for no web page")
	onScreen := flag.Bool("screen", false, "also draw on this terminal and use its keyboard")
	sshPort := flag.Uint("ssh-port", 22, "port that sshd uses")
	flag.Parse()
	if runtime.GOOS != "linux" {
		log.Fatal("Run this on the home server. Only Linux has /proc and /sys, where the state is.")
	}

	monitor := status.NewMonitor(uint16(*sshPort))
	go monitor.Run()
	if *port != 0 {
		ln := listen(*port)
		log.Printf("web page: http://%s", ln.Addr())
		server := &http.Server{Handler: newHandler(monitor.Last), ReadHeaderTimeout: 5 * time.Second}
		go func() { log.Fatal(server.Serve(ln)) }()
	}

	// Wait until someone presses Ctrl+C or systemd stops the program.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *onScreen {
		if err := screen.Run(ctx, monitor); err != nil {
			log.Fatal(err)
		}
	}
	<-ctx.Done()
}

// listen only accepts connections from 127.0.0.1. Other devices on the same Wi-Fi cannot connect.
func listen(port uint) net.Listener {
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if errors.Is(err, syscall.EADDRINUSE) {
		log.Fatalf("port %d is already in use. Is the dashboard running? (systemctl status dashboard, tmux ls)", port)
	} else if err != nil {
		log.Fatal(err)
	}
	return ln
}

// newHandler decides what each address shows.
//
//	/            the page (web folder)
//	/api/status  the state now (JSON). The page asks for it every 2 seconds
func newHandler(last func() status.Status) http.Handler {
	files, err := fs.Sub(web, "web")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(last())
	})
	return protect(mux)
}

// protect stops other websites from reading this page in secret.
//
// A bad website can change its own address to 127.0.0.1. The browser then thinks that this page is
// part of that site (DNS rebinding). Its requests have the name of the site as Host, so refuse them.
func protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host // there is no port
		}
		if host != "localhost" && host != "127.0.0.1" {
			http.Error(w, "Open this page as localhost", http.StatusForbidden)
			return
		}
		// Only run files from this server, not scripts from somewhere else or scripts hidden in HTML.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
