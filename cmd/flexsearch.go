package cmd

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	flexOpts               HACRunOpts
	flexSQL                bool
	flexMaxCount           int
	flexOut                queryOutput
	flexLocale             string
	flexQueryTimeout       int
	flexCancelQueryTimeout int
)

var flexSearchCmd = &cobra.Command{
	Use:   "flexsearch [query]",
	Short: "Execute a FlexibleSearch or SQL query via HAC",
	Example: `  hac flexsearch "SELECT {PK},{code} FROM {Product}"
  hac flexsearch --sql "SELECT * FROM products" -f csv > products.csv
  hac flexsearch "SELECT {code} FROM {Product}" -o products.csv -n 5000
  cat query.fxs | hac flexsearch -e s1 -f json | jq '.[].code'`,
	Args: cobra.MaximumNArgs(1),
	RunE: runFlexSearch,
}

func init() {
	rootCmd.AddCommand(flexSearchCmd)
	addHACFlags(flexSearchCmd, &flexOpts, defaultAspect)
	f := flexSearchCmd.Flags()
	f.BoolVar(&flexSQL, "sql", false, "execute as direct SQL (default: FlexibleSearch)")
	f.IntVarP(&flexMaxCount, "max-count", "n", 200, "maximum number of results")
	f.StringVarP(&flexLocale, "locale", "l", "", "locale for query execution (e.g. en, de)")
	f.IntVar(&flexQueryTimeout, "query-timeout", 0, "query timeout in milliseconds (0 = disabled)")
	f.IntVar(&flexCancelQueryTimeout, "cancel-query-timeout", 0, "cancel query timeout in milliseconds (0 = disabled)")
	addOutputFlags(flexSearchCmd, &flexOut)
}

func runFlexSearch(_ *cobra.Command, args []string) error {
	if err := flexOut.resolve(); err != nil {
		return err
	}

	// Resolve query: positional arg or stdin.
	var query string
	if len(args) > 0 {
		query = args[0]
	} else {
		stat, _ := os.Stdin.Stat()
		if stat.Mode()&os.ModeCharDevice == 0 {
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				return fmt.Errorf("reading query from stdin: %w", err)
			}
			query = strings.TrimSpace(string(data))
		}
	}
	if query == "" {
		return fmt.Errorf("provide a query as an argument or via stdin")
	}

	client, err := newHACClient(flexOpts)
	if err != nil {
		return err
	}

	req := hac.QueryRequest{
		Query:              query,
		MaxCount:           flexMaxCount,
		Locale:             flexLocale,
		QueryTimeout:       flexQueryTimeout,
		CancelQueryTimeout: flexCancelQueryTimeout,
	}

	spinner, _ := pterm.DefaultSpinner.Start("Executing query...")
	var result *hac.QueryResult
	if flexSQL {
		result, err = client.ExecuteSQL(req)
	} else {
		result, err = client.ExecuteFlexSearch(req)
	}
	if err != nil {
		spinner.Fail("Query failed")
		return err
	}
	spinner.Success(fmt.Sprintf("%d row(s) returned", result.ResultCount))

	if flagDebug {
		pterm.Debug.Printf("Server execution time: %dms\n", result.ExecutionTime)
	}

	if err := flexOut.write(result); err != nil {
		return err
	}
	warnIfTruncated(result, flexMaxCount)
	return nil
}

// valueToString converts a JSON-decoded value to a human-readable string.
// JSON numbers come in as float64; integers are formatted without decimals.
func valueToString(v interface{}) string {
	if v == nil {
		return "NULL"
	}
	if f, ok := v.(float64); ok {
		if f == float64(int64(f)) {
			return strconv.FormatInt(int64(f), 10)
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprintf("%v", v)
}

// checkFormat rejects a --format value outside allowed, before anything is sent to HAC.
func checkFormat(format string, allowed ...string) error {
	if !slices.Contains(allowed, format) {
		return fmt.Errorf("invalid --format %q: use one of %s", format, strings.Join(allowed, ", "))
	}
	return nil
}

// queryOutput holds the result flags shared by the query commands: -f, -o, --sep.
type queryOutput struct {
	format string
	file   string
	sep    string
}

func addOutputFlags(cmd *cobra.Command, o *queryOutput) {
	f := cmd.Flags()
	f.StringVarP(&o.format, "format", "f", "", "table, csv or json (default: from the -o extension, else table)")
	f.StringVarP(&o.file, "output", "o", "", "write the result to this file instead of stdout (overwrites)")
	f.StringVar(&o.sep, "sep", ";", `CSV separator, one character ('\t' = tab)`)
}

// resolve fills in the format and validates the flags before anything is sent to HAC.
func (o *queryOutput) resolve() error {
	if o.format == "" {
		o.format = "table"
		if ext := strings.ToLower(filepath.Ext(o.file)); ext == ".csv" || ext == ".json" {
			o.format = ext[1:]
		}
	}
	if err := checkFormat(o.format, "table", "csv", "json"); err != nil {
		return err
	}
	if o.sep == `\t` {
		o.sep = "\t"
	}
	if utf8.RuneCountInString(o.sep) != 1 || strings.ContainsAny(o.sep, "\"\r\n") {
		return fmt.Errorf("invalid --sep %q: use one character other than a quote or newline", o.sep)
	}
	if o.file != "" {
		if _, err := os.Stat(filepath.Dir(o.file)); err != nil {
			return fmt.Errorf("invalid --output: %w", err)
		}
	}
	return nil
}

// write prints the result to stdout, or to the -o file.
func (o *queryOutput) write(result *hac.QueryResult) error {
	if o.file == "" {
		return o.print(os.Stdout, result)
	}
	f, err := os.Create(o.file)
	if err != nil {
		return err
	}
	if err := o.print(f, result); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	pterm.Success.Printf("%d row(s) written to %s\n", len(result.Results), o.file)
	return nil
}

func (o *queryOutput) print(w io.Writer, result *hac.QueryResult) error {
	switch o.format {
	case "csv":
		sep, _ := utf8.DecodeRuneInString(o.sep)
		return printQueryCSV(w, result, sep)
	case "json":
		return printQueryJSON(w, result)
	default:
		return printQueryTable(w, result)
	}
}

// warnIfTruncated flags a result that hit the row limit: HAC does not report the total count.
func warnIfTruncated(result *hac.QueryResult, limit int) {
	if limit > 0 && len(result.Results) >= limit {
		pterm.Warning.Printf("%d rows = the row limit: the result is probably truncated, raise -n/--max-count\n", limit)
	}
}

func printQueryTable(out io.Writer, result *hac.QueryResult) error {
	if len(result.Headers) == 0 && len(result.Results) == 0 {
		pterm.Info.Println("No results.")
		return nil
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(result.Headers, "\t"))
	for _, row := range result.Results {
		strs := make([]string, len(row))
		for i, v := range row {
			strs[i] = valueToString(v)
		}
		fmt.Fprintln(w, strings.Join(strs, "\t"))
	}
	return w.Flush()
}

// printQueryCSV writes NULL as an empty cell, so it is not confused with the string "NULL".
func printQueryCSV(out io.Writer, result *hac.QueryResult, sep rune) error {
	w := csv.NewWriter(out)
	w.Comma = sep
	if len(result.Headers) > 0 {
		if err := w.Write(result.Headers); err != nil {
			return err
		}
	}
	for _, row := range result.Results {
		strs := make([]string, len(row))
		for i, v := range row {
			if v != nil {
				strs[i] = valueToString(v)
			}
		}
		if err := w.Write(strs); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

// printQueryJSON writes rows as an array of objects keyed by column header, in column order. A column without
// a name (COUNT without an alias) becomes col1, col2… by its position; repeated headers get _2, _3…
func printQueryJSON(out io.Writer, result *hac.QueryResult) error {
	keys := make([]string, len(result.Headers))
	seen := map[string]int{}
	for i, h := range result.Headers {
		h = cmp.Or(h, fmt.Sprintf("col%d", i+1))
		seen[h]++
		keys[i] = h
		if seen[h] > 1 {
			keys[i] = fmt.Sprintf("%s_%d", h, seen[h])
		}
	}
	rows := make([]json.RawMessage, 0, len(result.Results)) // built by hand: a map would sort the keys
	for _, row := range result.Results {
		fields := make([]string, 0, len(row))
		for i, v := range row[:min(len(row), len(keys))] {
			key, _ := json.Marshal(keys[i])
			value, err := json.Marshal(v)
			if err != nil {
				return err
			}
			fields = append(fields, string(key)+":"+string(value))
		}
		rows = append(rows, json.RawMessage("{"+strings.Join(fields, ",")+"}"))
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}
