// Package screen은 홈서버의 상태를 터미널에 글자로 그린다.
// 홈서버 노트북에는 창을 띄우는 프로그램이 없어서, 브라우저 대신 이것을 화면에 띄운다.
//
//	screen.go  터미널 준비하기, 1초마다 다시 그리기
//	draw.go    무엇을 어디에 그릴지
//	canvas.go  글자를 놓는 판
package screen

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"homeserver/internal/status"
)

const (
	bigFont  = "Lat15-Terminus32x16" // 한 글자가 가로 16, 세로 32픽셀이라 조금 떨어져서도 보인다
	fontTime = 10 * time.Second      // 화면 크기가 바뀌면 이만큼은 글꼴을 계속 다시 키운다
)

// Run은 ctx가 끝날 때까지 1초마다 화면을 다시 그린다. 상태는 last가 준다.
//
// 바뀐 곳만 고치지 않고 매번 전부 다시 그린다. 콘솔에는 커널이 보내는 메시지가 끼어들거나
// 부팅 중에 색이 원래대로 돌아갈 수 있는데, 다시 그리면 1초 안에 고쳐진다.
func Run(ctx context.Context, last func() status.Status) error {
	if width, _ := terminalSize(); width == 0 {
		return errors.New("터미널에서만 그릴 수 있습니다")
	}
	console := os.Getenv("TERM") == "linux" // 노트북 화면. 맥북에서 SSH로 켜면 다른 이름이다

	// 키보드를 눌러도 글자가 찍히거나 화면이 멈추지(Ctrl+S) 않게 하고, 누른 글자는 버린다.
	settings := run("stty", "-g") // 지금 설정
	run("stty", "-echo", "-icanon", "-ixon")
	go io.Copy(io.Discard, os.Stdin)
	fmt.Print("\x1b[?1049h") // 지금 화면을 따로 보관한다
	defer func() {
		if console {
			fmt.Print("\x1b]R") // 색을 원래대로
		}
		fmt.Print("\x1b[0m\x1b[H\x1b[2J\x1b[?1049l\x1b[?25h") // 지우고, 보관한 화면과 커서를 되돌린다
		run("stty", settings)
	}()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var width, height int
	var changed time.Time
	for {
		if w, h := terminalSize(); w != width || h != height { // 창 크기는 언제든 바뀔 수 있다
			width, height, changed = w, h, time.Now()
		}
		// 콘솔에서는 글꼴을 키운다. 부팅 중에 그래픽 장치가 늦게 켜지면 다른 프로그램이 글꼴을
		// 원래대로 돌려놓는데, 글꼴이 바뀌면 화면 크기도 바뀌므로 그때 다시 키운다.
		if console && time.Since(changed) < fontTime {
			run("setfont", bigFont)
			width, height = terminalSize()
		}
		if _, err := os.Stdout.WriteString(draw(last(), time.Now(), width, height, console).encode()); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// terminalSize는 터미널이 가로 몇 칸, 세로 몇 줄인지 커널에게 물어본다. 터미널이 아니면 0이다.
func terminalSize() (width, height int) {
	var size struct{ rows, columns, x, y uint16 }
	syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	return int(size.columns), int(size.rows)
}

// run은 터미널의 설정을 바꾸는 명령을 실행한다. 실패해도 그릴 수는 있으므로 오류는 무시한다.
func run(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin // stty와 setfont는 자기 입력에 연결된 터미널을 바꾼다
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}
