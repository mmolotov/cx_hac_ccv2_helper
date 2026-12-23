package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Hook input as Codex (Bash) and Gemini CLI (read_file) send it. Exit 2 blocks the call.
func TestDenySecretsHook(t *testing.T) {
	for input, want := range map[string]int{
		`{"tool_name":"Bash","tool_input":{"command":"cat ~/.config/hac/credentials.enc"}}`:              2,
		`{"tool_name":"Bash","tool_input":{"command":"jq . .config/sessions/shop_t1.json"}}`:             2,
		`{"tool_name":"read_file","tool_input":{"file_path":"/home/me/.config/hac/projects/shop.yaml"}}`: 2,
		`not json`: 2,
		// Codex keeps its own transcripts under sessions/: only the tool input counts.
		`{"transcript_path":"/home/me/.codex/sessions/a.jsonl","tool_name":"Bash","tool_input":{"command":"make check"}}`: 0,
	} {
		cmd := exec.Command(".agents/hooks/deny-secrets.sh")
		cmd.Stdin = strings.NewReader(input)
		out, _ := cmd.CombinedOutput()
		if got := cmd.ProcessState.ExitCode(); got != want {
			t.Errorf("%s: exit %d, want %d (%s)", input, got, want, out)
		}
	}
}
