package stdlib_test

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// Issue #565: 『礼節レベル取得』が NaN になる回帰テスト。
// 本家 TS 版は未設定の礼節レベルを 0 として扱う (plugin_system.mts の
// `if (!sys.__reisetu) { sys.__reisetu = 0 }`)。gonako も未設定
// (CommandState が Undefined) を 0 と扱わなければならない。

func callReisetsuCommand(t *testing.T, r *stdlib.Registry, ctx *fakeContext, name string) value.Value {
	t.Helper()
	e, ok := r.Lookup(name)
	if !ok || e.Fn == nil {
		t.Fatalf("%s が登録されていない", name)
	}
	got, err := e.Fn(ctx, nil)
	if err != nil {
		t.Fatalf("%s の実行に失敗: %v", name, err)
	}
	return got
}

func reisetsuLevelOf(t *testing.T, r *stdlib.Registry, ctx *fakeContext) float64 {
	t.Helper()
	got := callReisetsuCommand(t, r, ctx, "礼節レベル取得")
	n, ok := got.Number()
	if !ok {
		t.Fatalf("礼節レベル取得 の戻り値が数値でない: %v", got)
	}
	return n
}

func TestReisetsuUnsetIsZero(t *testing.T) {
	r := stdlib.NewRegistry()
	ctx := newContext()
	if got := reisetsuLevelOf(t, r, ctx); got != 0 {
		t.Errorf("何も呼んでいない状態の礼節レベル取得 = %v, want 0", got)
	}
}

func TestReisetsuIncrements(t *testing.T) {
	r := stdlib.NewRegistry()
	ctx := newContext()
	callReisetsuCommand(t, r, ctx, "ください")
	callReisetsuCommand(t, r, ctx, "お願")
	if got := reisetsuLevelOf(t, r, ctx); got != 2 {
		t.Errorf("ください＋お願 の後の礼節レベル取得 = %v, want 2", got)
	}
}

func TestReisetsuKeiguBonus(t *testing.T) {
	r := stdlib.NewRegistry()
	ctx := newContext()
	callReisetsuCommand(t, r, ctx, "敬具")
	if got := reisetsuLevelOf(t, r, ctx); got != 100 {
		t.Errorf("敬具 だけの後の礼節レベル取得 = %v, want 100", got)
	}
}

func TestReisetsuHaikeiResets(t *testing.T) {
	r := stdlib.NewRegistry()
	ctx := newContext()
	callReisetsuCommand(t, r, ctx, "です")
	callReisetsuCommand(t, r, ctx, "拝啓")
	if got := reisetsuLevelOf(t, r, ctx); got != 0 {
		t.Errorf("加算後に拝啓を呼んだ後の礼節レベル取得 = %v, want 0", got)
	}
}
