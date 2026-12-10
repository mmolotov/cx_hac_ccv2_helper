//go:build !unix

package ui

// shortcut: on Windows prompts still read stdin, so a piped query cannot be combined with a password
// prompt; open CONIN$ here if that is ever needed.
func attachTTY() {}
