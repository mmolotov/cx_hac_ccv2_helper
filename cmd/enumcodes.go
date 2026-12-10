package cmd

import (
	"fmt"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	enumOpts               HACRunOpts
	enumLocale             string
	enumMaxCount           int
	enumOut                queryOutput
	enumQueryTimeout       int
	enumCancelQueryTimeout int
)

var enumCodesCmd = &cobra.Command{
	Use:   "enumcodes <TypeCode>",
	Short: "List all codes for a SAP Commerce enum type",
	Example: `  hac enumcodes OrderStatus
  hac enumcodes ArticleApprovalStatus -l de -f csv`,
	Args: cobra.ExactArgs(1),
	RunE: runEnumCodes,
}

func init() {
	rootCmd.AddCommand(enumCodesCmd)
	addHACFlags(enumCodesCmd, &enumOpts, defaultAspect)
	f := enumCodesCmd.Flags()
	f.StringVarP(&enumLocale, "locale", "l", "en", "locale of the localized name (e.g. en, de)")
	f.IntVarP(&enumMaxCount, "max-count", "n", 1000, "maximum number of codes")
	addOutputFlags(enumCodesCmd, &enumOut)
	f.IntVar(&enumQueryTimeout, "query-timeout", 0, "query timeout in milliseconds (0 = disabled)")
	f.IntVar(&enumCancelQueryTimeout, "cancel-query-timeout", 0, "cancel query timeout in milliseconds (0 = disabled)")
}

func runEnumCodes(_ *cobra.Command, args []string) error {
	if err := enumOut.resolve(); err != nil {
		return err
	}
	typeCode := args[0]
	if err := validateTypeCode(typeCode); err != nil {
		return err
	}
	if err := validateLocale(enumLocale); err != nil {
		return err
	}
	query := fmt.Sprintf(
		"SELECT {CODE}, {NAME[%s]:o}, {PK} FROM {%s} ORDER BY {CODE}",
		enumLocale, typeCode,
	)

	client, err := newHACClient(enumOpts)
	if err != nil {
		return err
	}

	req := hac.QueryRequest{
		Query:              query,
		MaxCount:           enumMaxCount,
		QueryTimeout:       enumQueryTimeout,
		CancelQueryTimeout: enumCancelQueryTimeout,
	}

	spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Fetching enum codes for %s...", typeCode))
	result, err := client.ExecuteFlexSearch(req)
	if err != nil {
		spinner.Fail("Query failed")
		return err
	}
	spinner.Success(fmt.Sprintf("%d code(s) found", result.ResultCount))

	if flagDebug {
		pterm.Debug.Printf("Server execution time: %dms\n", result.ExecutionTime)
	}

	if err := enumOut.write(result); err != nil {
		return err
	}
	warnIfTruncated(result, enumMaxCount)
	return nil
}
