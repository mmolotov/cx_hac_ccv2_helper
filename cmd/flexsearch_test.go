package cmd

import (
	"bytes"
	"testing"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
)

func TestValueToString(t *testing.T) {
	cases := []struct {
		in   interface{}
		want string
	}{
		{nil, "NULL"},
		{float64(42), "42"},
		{float64(8796093055021), "8796093055021"},
		{1.5, "1.5"},
		{"abc", "abc"},
		{true, "true"},
	}
	for _, tc := range cases {
		if got := valueToString(tc.in); got != tc.want {
			t.Errorf("valueToString(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPrintQueryCSV(t *testing.T) {
	res := &hac.QueryResult{
		Headers: []string{"code", "name"},
		Results: [][]interface{}{{"p1", "a;b"}, {float64(2), nil}},
	}
	var buf bytes.Buffer
	if err := printQueryCSV(&buf, res, ';'); err != nil {
		t.Fatal(err)
	}
	want := "code;name\np1;\"a;b\"\n2;\n" // NULL is an empty cell
	if buf.String() != want {
		t.Errorf("printQueryCSV output = %q, want %q", buf.String(), want)
	}
	buf.Reset()
	if err := printQueryCSV(&buf, res, ','); err != nil {
		t.Fatal(err)
	}
	if want := "code,name\np1,a;b\n2,\n"; buf.String() != want {
		t.Errorf("printQueryCSV with ',' = %q, want %q", buf.String(), want)
	}
}

func TestPrintQueryTable(t *testing.T) {
	res := &hac.QueryResult{
		Headers: []string{"code", "pk"},
		Results: [][]interface{}{{"p1", float64(1)}},
	}
	var buf bytes.Buffer
	if err := printQueryTable(&buf, res); err != nil {
		t.Fatal(err)
	}
	want := "code  pk\np1    1\n"
	if buf.String() != want {
		t.Errorf("printQueryTable output = %q, want %q", buf.String(), want)
	}
}

func TestPrintQueryJSON(t *testing.T) {
	res := &hac.QueryResult{
		Headers: []string{"pk", "", "code", "pk"},
		Results: [][]interface{}{{float64(8796093022209), "<62>", "p1", nil}},
	}
	var buf bytes.Buffer
	if err := printQueryJSON(&buf, res); err != nil {
		t.Fatal(err)
	}
	want := "[\n  {\n    \"pk\": 8796093022209,\n    \"col2\": \"\\u003c62\\u003e\",\n    \"code\": \"p1\",\n    \"pk_2\": null\n  }\n]\n"
	if buf.String() != want {
		t.Errorf("printQueryJSON output = %q, want %q", buf.String(), want)
	}
	buf.Reset()
	if err := printQueryJSON(&buf, &hac.QueryResult{}); err != nil || buf.String() != "[]\n" {
		t.Errorf("empty result = %q, %v; want []", buf.String(), err)
	}
}

func TestQueryOutputResolve(t *testing.T) {
	tests := []struct {
		in         queryOutput
		wantFormat string
		wantErr    bool
	}{
		{queryOutput{sep: ";"}, "table", false},
		{queryOutput{file: "out.CSV", sep: ";"}, "csv", false},
		{queryOutput{file: "out.json", sep: ";"}, "json", false},
		{queryOutput{file: "out.txt", sep: ";"}, "table", false},
		{queryOutput{format: "csv", file: "out.json", sep: ";"}, "csv", false}, // explicit -f wins
		{queryOutput{format: "cvs", sep: ";"}, "", true},
		{queryOutput{sep: `\t`}, "table", false},
		{queryOutput{sep: ";;"}, "", true},
		{queryOutput{sep: `"`}, "", true},
		{queryOutput{file: "/no/such/dir/out.csv", sep: ";"}, "", true},
	}
	for _, tt := range tests {
		o := tt.in
		err := o.resolve()
		if (err != nil) != tt.wantErr {
			t.Errorf("%+v: err = %v, wantErr %v", tt.in, err, tt.wantErr)
			continue
		}
		if !tt.wantErr && o.format != tt.wantFormat {
			t.Errorf("%+v: format = %q, want %q", tt.in, o.format, tt.wantFormat)
		}
	}
	o := queryOutput{sep: `\t`}
	if err := o.resolve(); err != nil || o.sep != "\t" {
		t.Errorf(`--sep '\t' resolved to %q, %v`, o.sep, err)
	}
}
