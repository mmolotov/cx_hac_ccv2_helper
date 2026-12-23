package cmd

import (
	"strings"
	"testing"
)

func TestBuildCronJobsCondition(t *testing.T) {
	cases := []struct {
		field string
		value string
		like  bool
		want  string
	}{
		{
			field: "{cj.code}",
			value: "myBackofficeJob",
			like:  false,
			want:  "{cj.code} = 'myBackofficeJob'",
		},
		{
			field: "{j.code}",
			value: "myJob",
			like:  true,
			want:  "LOWER({j.code}) LIKE LOWER('%myJob%')",
		},
		{
			field: "{sj.springId}",
			value: "com.example.bean",
			like:  false,
			want:  "{sj.springId} = 'com.example.bean'",
		},
		{
			field: "{sj.springId}",
			value: "myBean",
			like:  true,
			want:  "LOWER({sj.springId}) LIKE LOWER('%myBean%')",
		},
		{
			field: "{cj.code}",
			value: "o'brien",
			like:  false,
			want:  "{cj.code} = 'o''brien'",
		},
		{
			field: "{j.code}",
			value: "x' OR '1'='1",
			like:  true,
			want:  "LOWER({j.code}) LIKE LOWER('%x'' OR ''1''=''1%')",
		},
	}
	for _, tc := range cases {
		got := buildCronJobsCondition(tc.field, tc.value, tc.like)
		if got != tc.want {
			t.Errorf("buildCronJobsCondition(%q, %q, %v) = %q, want %q",
				tc.field, tc.value, tc.like, got, tc.want)
		}
	}
}

func TestCronJobsQuery(t *testing.T) {
	if _, err := cronJobsQuery("", "", "", true); err == nil {
		t.Error("no filter: want an error, not every cron job")
	}
	got, err := cronJobsQuery("cj1", "", "bean1", false)
	if err != nil || !strings.Contains(got, " WHERE {cj.code} = 'cj1' AND {sj.springId} = 'bean1' ORDER BY ") {
		t.Errorf("two filters: %q, %v", got, err)
	}
}
