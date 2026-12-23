package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	groovyOpts     HACRunOpts
	groovyCommit   bool
	groovyAllNodes bool
)

var groovyCmd = &cobra.Command{
	Use:   "groovy [script | file.groovy | ./scripts/]",
	Short: "Execute Groovy scripts via HAC",
	Long: `Execute Groovy scripts via HAC.

The argument can be:
  - a path to a .groovy file
  - a path to a directory (all .groovy files executed in alphabetical order)
  - an inline script string
  - omitted: read from stdin

Runs once, on one node of the backoffice aspect. -a all runs it on one node of every aspect,
--all-nodes on every replica (each run is separate: a --commit script commits once per node).
With --commit on a production (p*) environment it asks for confirmation (skip with --yes).`,
	Example: `  hac groovy 'println spring.getBean("flexibleSearchService")'
  hac groovy fix.groovy -e s1 --commit
  hac groovy ./scripts/ -a all
  hac groovy 'println InetAddress.localHost.hostName' --all-nodes`,
	Args: cobra.MaximumNArgs(1),
	RunE: runGroovy,
}

func init() {
	rootCmd.AddCommand(groovyCmd)
	addHACFlags(groovyCmd, &groovyOpts, defaultAspect)
	addWriteFlags(groovyCmd, &groovyOpts)
	f := groovyCmd.Flags()
	f.BoolVar(&groovyCommit, "commit", false, "commit mode (default: false = rollback)")
	f.BoolVar(&groovyAllNodes, "all-nodes", false, "run on every replica of the aspect(s), not just one node")
}

func runGroovy(_ *cobra.Command, args []string) error {
	scripts, err := resolveScripts(args)
	if err != nil {
		return err
	}
	groovyOpts.Writes = groovyCommit // rollback mode needs no production confirmation
	groovyOpts.OneNode = !groovyAllNodes
	return runOnHAC(groovyOpts, func(client *hac.Client, _ hac.Target, out io.Writer) error {
		return executeScripts(client, out, scripts, groovyCommit)
	})
}

// namedScript is a script with a display name (filename or "inline").
type namedScript struct {
	name   string
	script string
}

// executeScripts runs all scripts sequentially on a single authenticated client.
func executeScripts(client *hac.Client, out io.Writer, scripts []namedScript, commit bool) error {
	multiScript := len(scripts) > 1
	var failed []error

	for _, s := range scripts {
		if multiScript {
			pterm.DefaultSection.Printf("Script: %s\n", s.name)
		}
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Executing %s...", s.name))
		result, err := client.ExecuteScript(hac.ScriptRequest{
			Script: s.script,
			Commit: commit,
		})
		if err != nil {
			spinner.Fail("Request failed")
		} else if err = result.Err(); err != nil {
			spinner.Fail("Script error")
		} else {
			spinner.Success("Done")
		}
		if result != nil {
			printScriptResult(out, result) // also what a failed script printed before its exception
		}
		if err != nil && !multiScript {
			return err
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", s.name, err))
		}
	}
	return errors.Join(failed...)
}

func printScriptResult(out io.Writer, result *hac.ScriptResult) {
	if result.OutputText != "" {
		fmt.Fprintln(out, strings.TrimRight(result.OutputText, "\n"))
	}
	if result.ExecutionResult != "" && result.ExecutionResult != "null" {
		fmt.Fprintf(out, "Result: %s\n", result.ExecutionResult) // stdout: it is data, not a log line
	}
}

// resolveScripts determines the script(s) to execute from the CLI arguments.
func resolveScripts(args []string) ([]namedScript, error) {
	if len(args) == 0 {
		stat, _ := os.Stdin.Stat()
		if stat.Mode()&os.ModeCharDevice == 0 {
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				return nil, fmt.Errorf("reading script from stdin: %w", err)
			}
			return []namedScript{{name: "stdin", script: strings.TrimSpace(string(data))}}, nil
		}
		return nil, fmt.Errorf("provide a script string, file path, directory, or pipe via stdin")
	}

	arg := args[0]
	info, err := os.Stat(arg)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("stat %q: %w", arg, err)
	}
	if err == nil && info.IsDir() {
		return loadScriptsFromDir(arg)
	}
	if err == nil && info.Mode().IsRegular() {
		data, err := os.ReadFile(arg)
		if err != nil {
			return nil, fmt.Errorf("reading %q: %w", arg, err)
		}
		return []namedScript{{name: filepath.Base(arg), script: string(data)}}, nil
	}
	// Treat as inline script string.
	return []namedScript{{name: "inline", script: arg}}, nil
}

// loadScriptsFromDir loads all *.groovy files from a directory in alphabetical order.
func loadScriptsFromDir(dir string) ([]namedScript, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading directory %q: %w", dir, err)
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".groovy") {
			files = append(files, e.Name())
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no .groovy files found in %q", dir)
	}
	sort.Strings(files)

	scripts := make([]namedScript, 0, len(files))
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("reading %q: %w", name, err)
		}
		scripts = append(scripts, namedScript{name: name, script: string(data)})
	}
	pterm.Info.Printf("Found %d script(s) in %q\n", len(scripts), dir)
	return scripts, nil
}
