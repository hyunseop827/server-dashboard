// dashboard는 홈서버에서 켠다. 홈서버의 상태를 두 곳에 보여 준다. 보기만 할 수 있다.
//
//   - 노트북 화면: -screen을 붙이면 지금 터미널에 글자로 그린다.
//   - 맥북 브라우저: SSH로 포트를 이어 두고 http://localhost:8080 을 연다.
//
// 평소에는 systemd가 부팅할 때 켠다(systemd/dashboard.service).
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

	"homeserver/internal/screen"
	"homeserver/internal/status"
)

// web 폴더는 실행 파일 안에 들어간다. 화면만 고쳐도 다시 빌드해야 한다.
//
//go:embed web
var web embed.FS

func main() {
	port := flag.Uint("port", 8080, "웹 페이지를 열 포트. 0이면 열지 않는다")
	onScreen := flag.Bool("screen", false, "지금 터미널에도 그린다")
	sshPort := flag.Uint("ssh-port", 22, "sshd가 쓰는 포트")
	flag.Parse()
	if runtime.GOOS != "linux" {
		log.Fatal("홈서버에서 켜세요. 상태가 적힌 /proc과 /sys는 리눅스에만 있습니다.")
	}

	monitor := status.NewMonitor(uint16(*sshPort))
	go monitor.Run()
	if *port != 0 {
		ln := listen(*port)
		log.Printf("웹 페이지를 열었음: http://%s", ln.Addr())
		server := &http.Server{Handler: newHandler(monitor.Last), ReadHeaderTimeout: 5 * time.Second}
		go func() { log.Fatal(server.Serve(ln)) }()
	}

	// Ctrl+C를 누르거나 systemd가 끄라고 할 때까지 기다린다.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *onScreen {
		if err := screen.Run(ctx, monitor.Last); err != nil {
			log.Fatal(err)
		}
	}
	<-ctx.Done()
}

// listen은 127.0.0.1에서만 기다린다. 같은 와이파이의 다른 기기는 접속할 수 없다.
func listen(port uint) net.Listener {
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if errors.Is(err, syscall.EADDRINUSE) {
		log.Fatalf("%d번 포트를 이미 쓰고 있습니다. 대시보드가 벌써 켜져 있는지 확인하세요 (systemctl status dashboard, tmux ls)", port)
	} else if err != nil {
		log.Fatal(err)
	}
	return ln
}

// newHandler는 주소마다 무엇을 보여 줄지 정한다.
//
//	/            화면 (web 폴더)
//	/api/status  지금 상태 (JSON). 화면이 2초마다 물어본다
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

// protect는 다른 웹사이트가 이 페이지를 몰래 읽지 못하게 막는다.
//
// 나쁜 웹사이트가 자기 주소를 127.0.0.1로 바꿔치기하면, 브라우저는 이 페이지를 그 사이트의
// 일부로 착각한다(DNS 리바인딩). 이때 요청의 Host에는 그 사이트 이름이 적혀 있으므로 거절한다.
func protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host // 포트가 없는 경우
		}
		if host != "localhost" && host != "127.0.0.1" {
			http.Error(w, "localhost로 접속하세요", http.StatusForbidden)
			return
		}
		// 이 서버가 준 파일만 실행한다. 다른 곳의 스크립트나 HTML에 섞인 스크립트는 막는다.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
