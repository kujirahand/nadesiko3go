package value

import (
	"math"
	"testing"
)

// FloatMod の整数の近道が math.Mod と同じ結果 (±0 の符号を含む) を返すことを、
// 代表値の総当たりで確かめる。
func TestFloatModMatchesMathMod(t *testing.T) {
	vals := []float64{
		0, math.Copysign(0, -1), 1, -1, 2, -2, 3, -3, 7, -7, 10, -10, 0.5, -0.5, 2.5, -2.5,
		1e15, -1e15, 1<<53 - 1, -(1<<53 - 1), 1 << 53, 1e300, -1e300,
		math.Inf(1), math.Inf(-1), math.NaN(), 4294967296, 9007199254740993, 123456789,
	}
	for _, x := range vals {
		for _, y := range vals {
			got, want := FloatMod(x, y), math.Mod(x, y)
			if math.IsNaN(want) {
				if !math.IsNaN(got) {
					t.Errorf("FloatMod(%v, %v) = %v, want NaN", x, y, got)
				}
				continue
			}
			if got != want || math.Signbit(got) != math.Signbit(want) {
				t.Errorf("FloatMod(%v, %v) = %v, want %v", x, y, got, want)
			}
		}
	}
}
