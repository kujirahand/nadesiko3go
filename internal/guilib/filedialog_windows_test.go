//go:build windows

package guilib

import (
	"syscall"
	"testing"
)

func countNULs(filter []uint16) int {
	n := 0
	for _, c := range filter {
		if c == 0 {
			n++
		}
	}
	return n
}

func TestWindowsDialogFilterPreservesSeparators(t *testing.T) {
	if got := countNULs(windowsDialogFilter([]string{".txt"})); got != 5 {
		t.Fatalf("Windows filter NUL count = %d, want 5", got)
	}
}

// 複数拡張子は「*.jpg;*.png」の1つのフィルター項目になり、NUL数は単一と変わらない。
func TestWindowsDialogFilterMultipleExtensions(t *testing.T) {
	filter := windowsDialogFilter([]string{".jpg", ".png"})
	if got := countNULs(filter); got != 5 {
		t.Fatalf("Windows filter NUL count = %d, want 5", got)
	}
	// 終端のNULを除いた先頭の項目名・パターン部分を確認する
	var parts []string
	start := 0
	for i, c := range filter {
		if c == 0 {
			parts = append(parts, syscall.UTF16ToString(filter[start:i]))
			start = i + 1
		}
	}
	if len(parts) < 2 || parts[1] != "*.jpg;*.png" {
		t.Fatalf("filter parts = %q", parts)
	}
}
