// stdlib.Arg の境界条件のテスト（#606 で arg()/argAt() を共通化した際に追加）。

package stdlib_test

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// 範囲内なら args[i] を、範囲外（負数・len 以上・空スライス）なら undefined を返すこと。
func TestArg(t *testing.T) {
	args := []value.Value{value.Number(10), value.Number(20), value.Number(30)}
	cases := []struct {
		name string
		args []value.Value
		i    int
		want value.Value
	}{
		{"先頭", args, 0, value.Number(10)},
		{"末尾", args, 2, value.Number(30)},
		{"len と同じ添字", args, 3, value.Undefined()},
		{"大きく範囲外", args, 99, value.Undefined()},
		{"負の添字", args, -1, value.Undefined()},
		{"空のスライス", []value.Value{}, 0, value.Undefined()},
	}
	for _, c := range cases {
		if got := stdlib.Arg(c.args, c.i); got != c.want {
			t.Errorf("%s: Arg(args, %d) = %#v, want %#v", c.name, c.i, got, c.want)
		}
	}
}
