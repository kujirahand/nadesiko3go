package vm

import (
	"errors"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/errs"
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// 外部命令から VM の入れ子呼び出しを開始するテスト用プラグイン。
type recoveryTestPlugin struct{}

func (recoveryTestPlugin) FuncList() lexer.FuncList {
	return lexer.FuncList{"回復試験": {Name: "回復試験", Type: "func"}}
}

func (recoveryTestPlugin) Impls() map[string]stdlib.Impl {
	return map[string]stdlib.Impl{
		"回復試験": func(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
			m := ctx.(*VM)
			return m.callClosure(m.FindFunc("F").ID, nil, nil), nil
		},
	}
}

func callWithPanicForTest(call func() (value.Value, error)) (v value.Value, err error, recovered any) {
	defer func() { recovered = recover() }()
	v, err = call()
	return
}

// #337/#588/#590: CallFunc と InvokeCommand の意図的な差を含めて、
// 各入口の正常復帰・panic の変換・フレームと命令数予算の復元を固定する。
func TestCallRecoverySemantics(t *testing.T) {
	languageErr := &errs.NakoError{Kind: errs.Runtime, File: "recovery.nako3", Line: 4, Msg: "試験エラー"}
	unknownErr := errors.New("Go panic")
	for _, api := range []string{"CallFunc", "InvokeCommand"} {
		for _, nested := range []bool{false, true} {
			placement := "external"
			if nested {
				placement = "nested"
			}
			for _, tc := range []struct {
				name  string
				panic any
			}{
				{"normal", nil},
				{"nako", nakoPanic{languageErr}},
				{"exit", exitPanic{7}},
				{"stop", stopPanic{}},
				{"unknown", unknownErr},
			} {
				t.Run(api+"/"+placement+"/"+tc.name, func(t *testing.T) {
					registry := stdlib.NewRegistry(recoveryTestPlugin{})
					prog, err := CompileWithRegistry("●Fとは\n  0を表示\nここまで\n●Gとは\n  0を表示\nここまで\n", "recovery.nako3", registry)
					if err != nil {
						t.Fatal(err)
					}
					m := New(prog, registry, &Collector{}, DefaultOptions())
					f, g := m.FindFunc("F"), m.FindFunc("G")
					if f == nil || g == nil {
						t.Fatal("テスト関数が見つかりません")
					}
					m.SetNative(f.ID, func(m *VM, _, _ []*value.Cell, _ *[ir.SpecialCount]value.Value) value.Value {
						return m.callClosure(g.ID, nil, nil)
					})
					m.SetNative(g.ID, func(m *VM, _, _ []*value.Cell, _ *[ir.SpecialCount]value.Value) value.Value {
						wantEntry, wantExecuted, wantExtended := 1, uint64(0), uint64(0)
						if nested {
							wantExecuted, wantExtended = 123, 456
							if api == "InvokeCommand" {
								wantEntry = 2
							}
						}
						if m.entry != wantEntry || m.executed != wantExecuted || m.extendedMaxInstructions != wantExtended {
							t.Errorf("入口: entry=%d executed=%d extended=%d, want %d/%d/%d",
								m.entry, m.executed, m.extendedMaxInstructions, wantEntry, wantExecuted, wantExtended)
						}
						m.executed += 8
						m.extendedMaxInstructions = 789
						if tc.panic != nil {
							panic(tc.panic)
						}
						return value.Number(42)
					})
					exercise := func() {
						m.executed, m.extendedMaxInstructions = 123, 456
						state, entry := m.CallState(), m.entry
						var call func() (value.Value, error)
						if api == "CallFunc" {
							call = func() (value.Value, error) { return m.CallFunc(f, nil) }
						} else {
							call = func() (value.Value, error) { return m.InvokeCommand("回復試験", nil) }
						}
						got, err, recovered := callWithPanicForTest(call)
						var wantPanic any
						var wantErr error
						want := value.Undefined()
						switch tc.panic {
						case nil:
							want = value.Number(42)
						case nakoPanic{languageErr}:
							wantErr = languageErr
						case exitPanic{7}:
							if nested && api == "CallFunc" {
								wantPanic = tc.panic
							}
						case stopPanic{}:
							if nested && api == "CallFunc" {
								wantPanic = tc.panic
							} else {
								wantErr = ErrStopped
							}
						default:
							if api == "CallFunc" {
								wantPanic = unknownErr
							} else {
								if err == nil || err.Error() != "命令『回復試験』の実行中にエラーが発生しました: Go panic" {
									t.Fatalf("未知の panic のエラー文: %v", err)
								}
								wantErr = err
							}
						}
						if recovered != wantPanic || err != wantErr {
							t.Errorf("panic=%#v err=%v, want panic=%#v err=%v", recovered, err, wantPanic, wantErr)
						}
						if wantPanic == nil && !value.StrictEquals(got, want) {
							t.Errorf("結果=%v, want %v", got, want)
						}
						if m.CallState() != state || m.entry != entry {
							t.Errorf("フレームまたは入口を復元していません: depth=%d entry=%d", m.depth, m.entry)
						}
						wantExecuted, wantExtended := uint64(123), uint64(456)
						if nested {
							wantExecuted, wantExtended = 131, 789
						}
						if m.executed != wantExecuted || m.extendedMaxInstructions != wantExtended {
							t.Errorf("予算: executed=%d extended=%d, want %d/%d", m.executed, m.extendedMaxInstructions, wantExecuted, wantExtended)
						}
					}
					if nested {
						m.SetNative(prog.Main, func(_ *VM, _, _ []*value.Cell, _ *[ir.SpecialCount]value.Value) value.Value {
							exercise()
							return value.Undefined()
						})
						if err := m.Run(); err != nil {
							t.Fatal(err)
						}
					} else {
						exercise()
					}
				})
			}
		}
	}
}
