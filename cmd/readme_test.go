package cmd

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	readmeHeadingRe = regexp.MustCompile(`(?m)^={2,4} (.+)$`)
	readmeExampleRe = regexp.MustCompile(`(?:^|[\s(])(?:\./|bin/)?hac ([a-z-].*)`)
	readmeWordRe    = regexp.MustCompile(`"[^"]*"|'[^']*'|[^\s"']+`)
	readmeFlagRowRe = regexp.MustCompile("(?m)^\\|`(?:-(\\w), )?--([\\w-]+)` \\|([^|]*)\\|")
	readmeToolRowRe = regexp.MustCompile("(?m)^\\|`(\\w+)` \\|")
)

func readReadme(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../README.adoc")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// readmeSections maps every heading to its text up to the next one; "prop get / prop set" counts for both.
func readmeSections(t *testing.T) map[string]string {
	text, sections := readReadme(t), map[string]string{}
	heads := readmeHeadingRe.FindAllStringSubmatchIndex(text, -1)
	for i, h := range heads {
		end := len(text)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		for name := range strings.SplitSeq(text[h[2]:h[3]], " / ") {
			sections[name] = text[h[1]:end]
		}
	}
	return sections
}

// Every command line in the listings of the README exists, with the flags it is shown with.
func TestReadmeExamples(t *testing.T) {
	rootCmd.InitDefaultVersionFlag()
	rootCmd.InitDefaultCompletionCmd()
	found := 0
	for i, listing := range strings.Split(strings.ReplaceAll(readReadme(t), "\\\n", ""), "\n----\n") {
		for line := range strings.Lines(listing) {
			m := readmeExampleRe.FindStringSubmatch(line)
			if i%2 == 0 || m == nil { // even: the text between two listings
				continue
			}
			found++
			var args []string
			for _, word := range readmeWordRe.FindAllString(m[1], -1) {
				if strings.ContainsAny(word[:1], "|>#") {
					break
				}
				args = append(args, strings.TrimRight(word, ")"))
			}
			cmd, rest, err := rootCmd.Find(args)
			if err != nil || !cmd.Runnable() && cmd != rootCmd {
				t.Errorf("no such command: %s", line)
				continue
			}
			for _, a := range rest {
				name, _, _ := strings.Cut(strings.TrimPrefix(a, "--"), "=")
				if strings.HasPrefix(a, "--") && cmd.Flag(name) == nil ||
					len(a) == 2 && a[0] == '-' && cmd.Flags().ShorthandLookup(a[1:]) == nil && cmd.InheritedFlags().ShorthandLookup(a[1:]) == nil {
					t.Errorf("no flag %s: %s", a, line)
				}
			}
		}
	}
	if found < 50 {
		t.Errorf("only %d examples found, does the README still use ---- for listings?", found)
	}
}

// Every command has a section in the README that names all its flags, and the flag tables have the real short forms
// and defaults.
func TestReadmeCommands(t *testing.T) {
	sections := readmeSections(t)
	var check func(c *cobra.Command)
	check = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			check(sub)
		}
		name := strings.TrimPrefix(c.CommandPath(), "hac ")
		if !c.Runnable() || name == "help" || strings.HasPrefix(name, "completion") {
			return
		}
		if name == "mcp" {
			name = "MCP server"
		}
		section, ok := sections[name]
		if !ok {
			t.Errorf("no section %q in the README", name)
			return
		}
		rows := map[string][]string{}
		for _, m := range readmeFlagRowRe.FindAllStringSubmatch(section, -1) {
			rows[m[2]] = m
			if c.Flag(m[2]) == nil {
				t.Errorf("%s: the README has a flag --%s, the command does not", name, m[2])
			}
		}
		c.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" {
				return
			}
			if !strings.Contains(section+sections["HAC commands"], "--"+f.Name) {
				t.Errorf("%s: --%s is not in the README", name, f.Name)
			}
			row, fromEnv := rows[f.Name], strings.Contains(f.Usage, "(env ")
			if row != nil && (row[1] != f.Shorthand || !fromEnv && !strings.Contains(row[3], f.DefValue)) {
				t.Errorf("%s: the README has %q, the command -%s, --%s with the default %q", name, row[0], f.Shorthand, f.Name, f.DefValue)
			}
		})
	}
	check(rootCmd)
}
