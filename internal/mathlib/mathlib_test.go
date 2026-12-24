package mathlib

import (
	"math"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

func TestPluginMathCommands(t *testing.T) {
	p := New()
	impls := p.Impls()
	tests := []struct {
		name string
		args []value.Value
		want float64
	}{
		{"SIN", []value.Value{value.Number(1)}, math.Sin(1)},
		{"HYPOT", []value.Value{value.Number(3), value.Number(4)}, 5},
		{"LOGN", []value.Value{value.Number(10), value.Number(10)}, 1},
		{"四捨五入", []value.Value{value.Number(3.5)}, 4},
		{"小数点四捨五入", []value.Value{value.Number(3.15), value.Number(1)}, 3.2},
	}
	for _, tt := range tests {
		got, err := impls[tt.name](nil, tt.args)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		n, _ := got.Number()
		if math.Abs(n-tt.want) > 1e-12 {
			t.Errorf("%s = %v, want %v", tt.name, n, tt.want)
		}
	}
}

func TestEveryMathCommandHasImplementation(t *testing.T) {
	p := New()
	impls := p.Impls()
	for name := range p.FuncList() {
		if impls[name] == nil {
			t.Errorf("数学命令『%s』に実装がない", name)
		}
	}
}

// 引数不足の場合も従来どおり undefined または NaN として扱う。
func TestMathCommandMissingArguments(t *testing.T) {
	impls := New().Impls()
	for _, tt := range []struct {
		name     string
		args     []value.Value
		wantKind value.Kind
	}{
		{"SIN", nil, value.KindNumber},
		{"HYPOT", []value.Value{value.Number(3)}, value.KindNumber},
		{"座標角度計算", []value.Value{}, value.KindUndefined},
		{"乱数", nil, value.KindUndefined},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := impls[tt.name](nil, tt.args)
			if err != nil || got.Kind() != tt.wantKind {
				t.Fatalf("got %#v, %v; want kind %v", got, err, tt.wantKind)
			}
			if tt.wantKind == value.KindNumber {
				n, _ := got.Number()
				if !math.IsNaN(n) {
					t.Fatalf("got %v; want NaN", n)
				}
			}
		})
	}
}

// 配列を受け取る命令と乱数命令も引数の型を維持する。
func TestMathCommandArgumentTypes(t *testing.T) {
	impls := New().Impls()
	for _, tt := range []struct {
		name string
		args []value.Value
		want float64
	}{
		{"座標角度計算", []value.Value{value.ArrayValue(value.NewArray(value.Number(1), value.Number(1)))}, 45},
		{"乱数", []value.Value{value.Number(1)}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := impls[tt.name](nil, tt.args)
			n, ok := got.Number()
			if err != nil || !ok || math.Abs(n-tt.want) > 1e-12 || math.IsNaN(n) {
				t.Fatalf("got %#v, %v; want %v", got, err, tt.want)
			}
		})
	}
}
