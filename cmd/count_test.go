package cmd

import (
	"io"
	"os"
	"testing"
)

func TestBuildCountQuery(t *testing.T) {
	cases := []struct {
		typeCode string
		where    string
		want     string
	}{
		{
			typeCode: "Product",
			want:     "SELECT count({PK}) FROM {Product}",
		},
		{
			typeCode: "Order",
			where:    "{status} = 'CREATED'",
			want:     "SELECT count({PK}) FROM {Order} WHERE {status} = 'CREATED'",
		},
	}
	for _, tc := range cases {
		got := buildCountQuery(tc.typeCode, tc.where)
		if got != tc.want {
			t.Errorf("buildCountQuery(%q, %q) = %q, want %q", tc.typeCode, tc.where, got, tc.want)
		}
	}
}

// The number goes to stdout, for n=$(hac count Product): pterm writes to stderr.
func TestCountPrintsToStdout(t *testing.T) {
	startFakeHAC(t, &fakeHAC{answer: map[string]any{"headers": []string{""}, "resultList": [][]any{{"42"}}}},
		map[string][]string{"backoffice": {"backoffice-1"}})
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	err = runCount(countCmd, []string{"Product"})
	os.Stdout = stdout
	w.Close()
	if out, _ := io.ReadAll(r); err != nil || string(out) != "42\n" {
		t.Errorf("stdout = %q, err = %v, want 42", out, err)
	}
}
