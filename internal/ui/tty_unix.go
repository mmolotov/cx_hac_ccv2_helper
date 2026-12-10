//go:build unix

package ui

import (
	"io"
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

// DetachStdio hands stdin/stdout to the caller (the MCP stdio transport) and points fd 0 at /dev/null and
// fd 1 at stderr: a prompt then fails instead of reading protocol input, a stray print cannot corrupt it.
func DetachStdio() (io.ReadCloser, io.WriteCloser, error) {
	ttyOnce.Do(func() {}) // never attach the terminal: the agent's client owns it
	in, err := unix.Dup(unix.Stdin)
	if err != nil {
		return nil, nil, err
	}
	out, err := unix.Dup(unix.Stdout)
	if err != nil {
		return nil, nil, err
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		return nil, nil, err
	}
	defer null.Close()
	if err := unix.Dup2(int(null.Fd()), unix.Stdin); err != nil {
		return nil, nil, err
	}
	if err := unix.Dup2(unix.Stderr, unix.Stdout); err != nil {
		return nil, nil, err
	}
	return os.NewFile(uintptr(in), "stdin"), os.NewFile(uintptr(out), "stdout"), nil
}
