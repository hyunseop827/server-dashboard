// dashboard shows the state of the home server on the terminal that it runs in, and does what its
// keyboard says. systemd starts it on the screen of the laptop at boot (setup/dashboard.service).
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"server-dashboard/internal/screen"
	"server-dashboard/internal/status"
)

func main() {
	if runtime.GOOS != "linux" {
		log.Fatal("Run this on the home server. Only Linux has /proc and /sys, where the state is.")
	}
	monitor := status.NewMonitor()
	go monitor.Run()

	// Run until someone presses Ctrl+C or systemd stops the program.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := screen.Run(ctx, monitor); err != nil {
		log.Fatal(err)
	}
}
