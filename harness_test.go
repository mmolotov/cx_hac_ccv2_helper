package main

import (
	"os"
	"os/exec"
	"path/filepath"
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

// A push is refused if a new commit has a word of .git/info/private-words in its message or content, or without that
// list. Commits that are on the remote already do not count.
func TestPrePushHook(t *testing.T) {
	hook, err := filepath.Abs(".agents/git-hooks/pre-push")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run := func(stdin, name string, args ...string) (string, int) {
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(stdin)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=a",
			"GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
		out, _ := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), cmd.ProcessState.ExitCode()
	}
	run("", "git", "init", "-q")
	deleted := strings.Repeat("0", 40)
	for _, tc := range []struct {
		name, words, message, content string
		want                          int
	}{
		{"no list", "", "one", "1", 1},
		{"clean", "acme\n\\bab\\b\n", "two", "tab", 0},
		{"content", "acme\n", "three", "host: ACME-shop", 1},
		{"message", "acme\n", "for acme", "4", 1},
		{"clean after a published one", "acme\n", "five", "5", 0},
		{"broken expression", "ac(me\n", "six", "6", 1},
	} {
		if err := os.WriteFile(filepath.Join(dir, ".git/info/private-words"), []byte(tc.words), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(tc.content+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		run("", "git", "add", "f.txt")
		if out, code := run("", "git", "commit", "-qm", tc.message); code != 0 {
			t.Fatal(out)
		}
		sha, _ := run("", "git", "rev-parse", "HEAD")
		if out, got := run("refs/heads/x "+sha+" refs/heads/x "+deleted+"\n", hook, "origin", "url"); got != tc.want {
			t.Errorf("%s: exit %d, want %d (%s)", tc.name, got, tc.want, out)
		}
		run("", "git", "update-ref", "refs/remotes/origin/x", sha) // as if it was pushed
	}
	if out, got := run("(delete) "+deleted+" refs/heads/x "+deleted+"\n", hook, "origin", "url"); got != 0 {
		t.Errorf("deleting a branch: exit %d (%s)", got, out)
	}
}

// The live check must not become a way around the questions about Groovy and changes.
func TestMCPCallIsReadOnly(t *testing.T) {
	out, err := exec.Command(".agents/scripts/mcp-call.py", "any", `[["groovy", {"script": "1"}]]`).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "only read-only tools") {
		t.Errorf("groovy was not refused: %s", out)
	}
}
