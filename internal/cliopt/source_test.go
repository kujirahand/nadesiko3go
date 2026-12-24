package cliopt

import (
	"reflect"
	"testing"
)

func TestSplitSource(t *testing.T) {
	cases := []struct {
		args, rest []string
		source     string
	}{
		{nil, nil, ""},
		{[]string{"--out", "output", "file", "extra"}, []string{"--out", "output", "extra"}, "file"},
		{[]string{"file", "--out", "output"}, []string{"--out", "output"}, "file"},
		{[]string{"--out=output", "--list", "file"}, []string{"--out=output", "--list"}, "file"},
		{[]string{"--out", "-foo", "file"}, []string{"--out", "-foo"}, "file"},
		{[]string{"--out"}, []string{"--out"}, ""},
	}
	for _, tc := range cases {
		got, rest := SplitSource(tc.args, "out")
		if got != tc.source || !reflect.DeepEqual(rest, tc.rest) {
			t.Fatalf("%q: got (%q,%q) want (%q,%q)", tc.args, got, rest, tc.source, tc.rest)
		}
	}
}
