// stdlib.AddCommands / stdlib.CommandImpls のテスト（#606 で命令宣言を
// Command 型へ共通化した際に追加）。フラグの写し間違いを検出するのが目的。

package stdlib_test

import (
	"reflect"
	"sort"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// dummyImpl は呼ばれると n を返すダミーの命令実装を作ります。
// 戻り値を見れば、どの実装が呼ばれたかを判別できます。
func dummyImpl(n float64) stdlib.Impl {
	return func(ctx stdlib.Context, args []value.Value) (value.Value, error) {
		return value.Number(n), nil
	}
}

// 各 Command のフィールドが FuncItem の対応するフィールドへ写ること。
// Pure は命令ごとの指定と第3引数の既定値の OR になること。
func TestAddCommands(t *testing.T) {
	type want struct {
		josi           [][]string
		returnNone     bool
		pure           bool
		isVariableJosi bool
		asyncFn        bool
	}
	cases := []struct {
		name     string
		pure     bool // AddCommands の第3引数（既定値）
		commands map[string]stdlib.Command
		want     map[string]want
	}{
		{
			name: "既定値 pure=false",
			pure: false,
			commands: map[string]stdlib.Command{
				// 命令自身の Pure が true
				"純粋命令": {
					Josi: [][]string{{"を", "の"}, {"で"}},
					Pure: true,
					Fn:   dummyImpl(1),
				},
				// どちらも false。ReturnNone / Variadic / Async を立てる
				"非同期命令": {
					Josi:       [][]string{{"に"}},
					ReturnNone: true,
					Variadic:   true,
					Async:      true,
					Fn:         dummyImpl(2),
				},
			},
			want: map[string]want{
				"純粋命令":  {josi: [][]string{{"を", "の"}, {"で"}}, pure: true},
				"非同期命令": {josi: [][]string{{"に"}}, returnNone: true, isVariableJosi: true, asyncFn: true},
			},
		},
		{
			name: "既定値 pure=true",
			pure: true,
			commands: map[string]stdlib.Command{
				// 命令側は false だが既定値で true になる
				"既定純粋命令": {
					Josi:     [][]string{},
					Variadic: true,
					Fn:       dummyImpl(3),
				},
			},
			want: map[string]want{
				"既定純粋命令": {josi: [][]string{}, pure: true, isVariableJosi: true},
			},
		},
	}
	for _, c := range cases {
		list := lexer.FuncList{}
		stdlib.AddCommands(list, c.commands, c.pure)
		if len(list) != len(c.want) {
			t.Errorf("%s: len(list) = %d, want %d", c.name, len(list), len(c.want))
		}
		for name, w := range c.want {
			item, ok := list[name]
			if !ok || item == nil {
				t.Errorf("%s: %q が FuncList にない", c.name, name)
				continue
			}
			if item.Name != name {
				t.Errorf("%s: %q の Name = %q", c.name, name, item.Name)
			}
			if item.Type != "func" {
				t.Errorf("%s: %q の Type = %q, want \"func\"", c.name, name, item.Type)
			}
			if !reflect.DeepEqual(item.Josi, w.josi) {
				t.Errorf("%s: %q の Josi = %v, want %v", c.name, name, item.Josi, w.josi)
			}
			if item.ReturnNone != w.returnNone {
				t.Errorf("%s: %q の ReturnNone = %v, want %v", c.name, name, item.ReturnNone, w.returnNone)
			}
			if item.Pure != w.pure {
				t.Errorf("%s: %q の Pure = %v, want %v", c.name, name, item.Pure, w.pure)
			}
			if item.IsVariableJosi != w.isVariableJosi {
				t.Errorf("%s: %q の IsVariableJosi = %v, want %v", c.name, name, item.IsVariableJosi, w.isVariableJosi)
			}
			if item.AsyncFn != w.asyncFn {
				t.Errorf("%s: %q の AsyncFn = %v, want %v", c.name, name, item.AsyncFn, w.asyncFn)
			}
		}
	}
}

// 命令名のキー集合を保ち、各キーに元の Command.Fn が入ること。
func TestCommandImpls(t *testing.T) {
	commands := map[string]stdlib.Command{
		"命令A": {Fn: dummyImpl(10)},
		"命令B": {Fn: dummyImpl(20), Pure: true},
		"命令C": {Fn: dummyImpl(30), Async: true},
	}
	want := map[string]value.Value{
		"命令A": value.Number(10),
		"命令B": value.Number(20),
		"命令C": value.Number(30),
	}
	impls := stdlib.CommandImpls(commands)

	// キー集合が一致すること
	keys := func(m map[string]stdlib.Impl) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	wantKeys := make([]string, 0, len(want))
	for k := range want {
		wantKeys = append(wantKeys, k)
	}
	sort.Strings(wantKeys)
	if got := keys(impls); !reflect.DeepEqual(got, wantKeys) {
		t.Errorf("キー集合 = %v, want %v", got, wantKeys)
	}

	// 各実装を呼び、元の Fn の戻り値と一致することで同一性を確かめる
	for name, w := range want {
		fn := impls[name]
		if fn == nil {
			t.Errorf("%q の実装が nil", name)
			continue
		}
		got, err := fn(nil, nil)
		if err != nil {
			t.Errorf("%q の実装がエラー: %v", name, err)
			continue
		}
		if got != w {
			t.Errorf("%q の実装の戻り値 = %#v, want %#v", name, got, w)
		}
	}
}
