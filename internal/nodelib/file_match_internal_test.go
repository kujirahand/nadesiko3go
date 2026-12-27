package nodelib

import (
	"path/filepath"
	"testing"
)

// matchMaskCI の大小文字無視・文字クラス・否定・書式エラーの扱いを確認する
func TestMatchMaskCI(t *testing.T) {
	tests := []struct {
		name, mask string
		want       bool
	}{
		{"a.jpg", "*.JPG", true},
		{"a.jpg", "*.png", false},
		{"file1.txt", "file[0-9]*.txt", true},
		{"fileA.txt", "file[0-9]*.txt", false},
		{"A.JPG", "[ab]*.jpg", true},
		{"c.JPG", "[ab]*.jpg", false},
		{"_test.txt", "[A-z]*.txt", true},
		{"A.txt", "[^a]*.txt", false},
		{"b.txt", "[^a]*.txt", true},
		{"a.txt", "[^a]*.txt", false},
		{"Report01.jpg", "report*.jpg", true},
		{"abc", "a?c", true},
		{"ac", "a?c", false},
		{"abbc", "a*c", true},
		{"", "*", true},
		{"", "?", false},
		{"x.txt", "[a", false},
		{"_.txt", "[0-Z]*.txt", false},
		{"a.txt", "[0-Z]*.txt", true},
		{"_.txt", "[^0-Z]*.txt", true},
		{"A.txt", "[0-Z]*.txt", true},
	}
	if filepath.Separator == '/' {
		tests = append(tests,
			struct {
				name, mask string
				want       bool
			}{"file?.txt", `file\?.txt`, true},
			struct {
				name, mask string
				want       bool
			}{"fileX.txt", `file\?.txt`, false},
		)
	}
	for _, tt := range tests {
		if got := matchMaskCI(tt.name, tt.mask); got != tt.want {
			t.Errorf("matchMaskCI(%q, %q) = %v, want %v", tt.name, tt.mask, got, tt.want)
		}
	}
}
