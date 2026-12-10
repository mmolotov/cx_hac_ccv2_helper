//go:build !unix

package ui

import (
	"io"
	"os"
)

// shortcut: on Windows prompts still read stdin, so a piped query cannot be combined with a password
// prompt; open CONIN$ here if that is ever needed.
func attachTTY() {}

// DetachStdio returns stdin/stdout for the MCP stdio transport.
// shortcut: on Windows fds 0/1 are not redirected, so a prompt or stray print would hit the protocol
// stream; the MCP server never prompts on purpose, revisit if hac mcp is used on Windows.
func DetachStdio() (io.ReadCloser, io.WriteCloser, error) {
	ttyOnce.Do(func() {})
	return os.Stdin, os.Stdout, nil
}
