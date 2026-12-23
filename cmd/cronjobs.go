package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	cronJobsOpts     HACRunOpts
	cronJobsCronJob  string
	cronJobsJob      string
	cronJobsBean     string
	cronJobsLike     bool
	cronJobsMaxCount int
	cronJobsOut      queryOutput
)

// One row per trigger. shortcut: a trigger set on the job itself is not shown, join {t.job} too if someone uses them.
const cronJobsQuery = `SELECT {j.code} as job, {cj.code} as cron_job, {cj.pk} as pk, {status.code} as status,` +
	` {result.code} as result, {cj.startTime} as start_time, {cj.endTime} as end_time,` +
	` datediff(second, {cj.startTime}, {cj.endTime}) as duration_sec, {cj.active} as active,` +
	` {t.cronExpression} as cron_expression, {t.active} as trigger_active,` +
	` CASE WHEN {cj.active} = 1 AND {t.active} = 1 THEN {t.activationTime} END as next_run` + // the date stays when either is off
	` FROM {job as j` +
	` JOIN cronjob as cj ON {cj.job}={j.pk}` +
	` LEFT JOIN servicelayerjob as sj ON {j.pk}={sj.pk}` +
	` LEFT JOIN CronJobStatus as status ON {cj.status}={status.pk}` +
	` LEFT JOIN CronJobResult as result ON {cj.result}={result.pk}` +
	` LEFT JOIN Trigger as t ON {t.cronJob}={cj.pk}}` +
	` WHERE %s` +
	` ORDER BY {cj.startTime} DESC, {cj.code}`

var cronJobsCmd = &cobra.Command{
	Use:   "cronjobs",
	Short: "Show the last run and the triggers of CronJobs via FlexibleSearch",
	Example: `  hac cronjobs --cronjob myBackofficeJob
  hac cronjobs --job myJob --like
  hac cronjobs --bean myBean -f csv`,
	RunE: runCronJobs,
}

func init() {
	rootCmd.AddCommand(cronJobsCmd)
	addHACFlags(cronJobsCmd, &cronJobsOpts, defaultAspect)
	f := cronJobsCmd.Flags()
	f.StringVarP(&cronJobsCronJob, "cronjob", "c", "", "filter by CronJob code")
	f.StringVarP(&cronJobsJob, "job", "j", "", "filter by Job code")
	f.StringVarP(&cronJobsBean, "bean", "b", "", "filter by ServiceLayerJob spring bean ID")
	f.BoolVar(&cronJobsLike, "like", false, "use LIKE instead of exact match")
	f.IntVarP(&cronJobsMaxCount, "max-count", "n", 200, "maximum number of results")
	addOutputFlags(cronJobsCmd, &cronJobsOut)
}

func buildCronJobsCondition(field, value string, like bool) string {
	value = escapeSQLString(value)
	if like {
		return fmt.Sprintf("LOWER(%s) LIKE LOWER('%%%s%%')", field, value)
	}
	return fmt.Sprintf("%s = '%s'", field, value)
}

// cronJobsCondition is the WHERE of cronJobsQuery. It needs at least one filter; several must all match.
func cronJobsCondition(cronJob, job, bean string, like bool) (string, error) {
	var where []string
	for _, f := range [][2]string{{"{cj.code}", cronJob}, {"{j.code}", job}, {"{sj.springId}", bean}} {
		if f[1] != "" {
			where = append(where, buildCronJobsCondition(f[0], f[1], like))
		}
	}
	if where == nil {
		return "", errors.New("one of cronjob, job or bean is required")
	}
	return strings.Join(where, " AND "), nil
}

func runCronJobs(_ *cobra.Command, _ []string) error {
	if err := cronJobsOut.resolve(); err != nil {
		return err
	}
	where, err := cronJobsCondition(cronJobsCronJob, cronJobsJob, cronJobsBean, cronJobsLike)
	if err != nil {
		return err
	}

	client, err := newHACClient(cronJobsOpts)
	if err != nil {
		return err
	}

	spinner, _ := pterm.DefaultSpinner.Start("Fetching CronJob statistics...")
	result, err := client.ExecuteFlexSearch(hac.QueryRequest{Query: fmt.Sprintf(cronJobsQuery, where), MaxCount: cronJobsMaxCount})
	if err != nil {
		spinner.Fail("Query failed")
		return err
	}
	spinner.Success(fmt.Sprintf("%d row(s) returned", result.ResultCount))

	if err := cronJobsOut.write(result); err != nil {
		return err
	}
	warnIfTruncated(result, cronJobsMaxCount)
	return nil
}
