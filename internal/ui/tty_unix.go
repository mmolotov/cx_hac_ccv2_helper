//go:build unix

package ui

import (
	"os"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// attachTTY points fd 0 at the controlling terminal when stdin is piped (a query or script was read
// from it): readline reads prompt input and switches raw mode on fd 0, not on os.Stdin.
func attachTTY() {
	if term.IsTerminal(unix.Stdin) {
		return
	}
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return // no terminal (cron, CI): prompts fail as before
	}
	defer tty.Close()
	_ = unix.Dup2(int(tty.Fd()), unix.Stdin)
}
