package stdlib_test

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// 不正な UTF-8 を含む文字列でも、従来の []rune 変換と同じく不正なバイトが
// 1バイトにつき1文字の U+FFFD として扱われることを確かめる (#320 レビュー対応)。
func TestInvalidUTF8Substring(t *testing.T) {
	r := stdlib.NewRegistry()
	ctx := newContext()
	call := func(cmd string, args ...value.Value) string {
		e, ok := r.Lookup(cmd)
		if !ok || e.Fn == nil {
			t.Fatalf("%s が登録されていない", cmd)
		}
		got, err := e.Fn(ctx, args)
		if err != nil {
			t.Fatal(err)
		}
		return value.ToString(got)
	}
	s := value.String("\xffA\xff\xfeB")
	n := func(f float64) value.Value { return value.Number(f) }
	const fffd = "�"

	tests := []struct {
		name string
		got  string
		want string
	}{
		{"何文字目", call("何文字目", s, value.String(fffd)), "1"},
		{"文字検索", call("文字検索", s, n(2), value.String(fffd)), "3"},
		{"文字左部分", call("文字左部分", s, n(1)), fffd},
		{"文字抜出", call("文字抜出", s, n(3), n(2)), fffd + fffd},
		{"文字右部分", call("文字右部分", s, n(3)), fffd + fffd + "B"},
		{"文字挿入", call("文字挿入", s, n(2), value.String("-")), fffd + "-A" + fffd + fffd + "B"},
		{"文字削除", call("文字削除", s, n(2), n(1)), fffd + fffd + fffd + "B"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}
