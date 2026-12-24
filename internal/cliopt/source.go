package cliopt

import (
	"slices"
	"strings"
)

// SplitSource はフラグやその値でない最初の引数をソースとして取り出す。
func SplitSource(args []string, valueFlags ...string) (source string, rest []string) {
	valueExpected := false
	for _, a := range args {
		switch {
		case valueExpected:
			valueExpected = false
		case strings.HasPrefix(a, "-"):
			// 『--out NAME』などの形なら次の引数は値
			name := strings.TrimLeft(strings.Split(a, "=")[0], "-")
			valueExpected = !strings.Contains(a, "=") && slices.Contains(valueFlags, name)
		case source == "":
			source = a
			continue
		}
		rest = append(rest, a)
	}
	return source, rest
}
