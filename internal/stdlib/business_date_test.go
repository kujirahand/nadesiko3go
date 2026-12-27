package stdlib_test

import (
	"math"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// 業務日付（営業日・祝日・月末）の命令のテスト (#644)
func TestBusinessDate(t *testing.T) {
	r := stdlib.NewRegistry()
	ctx := newContext()
	call := func(cmd string, args ...value.Value) (value.Value, error) {
		e, ok := r.Lookup(cmd)
		if !ok || e.Fn == nil {
			t.Fatalf("%s が登録されていない", cmd)
		}
		return e.Fn(ctx, args)
	}
	must := func(cmd string, args ...value.Value) value.Value {
		t.Helper()
		v, err := call(cmd, args...)
		if err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
		return v
	}
	s := func(x string) value.Value { return value.String(x) }
	n := func(x float64) value.Value { return value.Number(x) }
	holidays := func(year int) []string {
		t.Helper()
		out := []string{}
		arr, _ := must("祝日一覧取得", n(float64(year))).Array()
		for _, v := range arr.Values() {
			out = append(out, value.ToString(v))
		}
		return out
	}
	contains := func(list []string, want ...string) {
		t.Helper()
		for _, w := range want {
			found := false
			for _, x := range list {
				if x == w {
					found = true
				}
			}
			if !found {
				t.Errorf("祝日一覧に %s がない: %v", w, list)
			}
		}
	}

	t.Run("祝日一覧/2024", func(t *testing.T) {
		h := holidays(2024)
		if len(h) != 21 {
			t.Errorf("2024年の祝日数 = %d, want 21: %v", len(h), h)
		}
		contains(h, "2024/01/01", "2024/01/08", "2024/02/12", "2024/02/23", "2024/03/20",
			"2024/04/29", "2024/05/06", "2024/07/15", "2024/08/12", "2024/09/23", "2024/10/14", "2024/11/04")
	})
	t.Run("祝日一覧/2025", func(t *testing.T) {
		h := holidays(2025)
		if len(h) != 19 {
			t.Errorf("2025年の祝日数 = %d, want 19: %v", len(h), h)
		}
		contains(h, "2025/02/24", "2025/03/20", "2025/04/29", "2025/09/23", "2025/11/24", "2025/05/06")
	})
	t.Run("祝日一覧/2026", func(t *testing.T) {
		h := holidays(2026)
		if len(h) != 18 {
			t.Errorf("2026年の祝日数 = %d, want 18: %v", len(h), h)
		}
		contains(h, "2026/04/29", "2026/05/06", "2026/09/21", "2026/09/22", "2026/09/23")
		for i := 1; i < len(h); i++ {
			if h[i-1] >= h[i] {
				t.Errorf("昇順でない: %v", h)
			}
		}
	})
	t.Run("祝日一覧/2030まで固定日", func(t *testing.T) {
		for y := 2024; y <= 2030; y++ {
			p := func(md string) string { return strings.Replace(md, "Y", itoa(y), 1) }
			contains(holidays(y), p("Y/01/01"), p("Y/05/03"), p("Y/11/03"), p("Y/11/23"))
		}
	})
	t.Run("祝日一覧/五輪特例", func(t *testing.T) {
		contains(holidays(2020), "2020/07/23", "2020/07/24", "2020/08/10")
		contains(holidays(2021), "2021/07/22", "2021/07/23", "2021/08/08", "2021/08/09")
		contains(holidays(2019), "2019/04/30", "2019/05/01", "2019/05/02", "2019/10/22")
	})

	check := func(cmd string, want string, args ...value.Value) {
		t.Helper()
		if got := value.ToString(must(cmd, args...)); got != want {
			t.Errorf("%s(%v) = %q, want %q", cmd, args, got, want)
		}
	}
	t.Run("営業日", func(t *testing.T) {
		check("営業日", "true", s("2026/01/05"))
		check("営業日", "false", s("2026/01/01"))
		check("営業日", "false", s("2026/01/10"))
		check("営業日", "false", s("2026/09/22"))
	})
	t.Run("祝日", func(t *testing.T) {
		check("祝日", "true", s("2026/05/03"))
		check("祝日", "true", s("2026/05/06"))
		check("祝日", "false", s("2026/01/05"))
	})
	t.Run("営業日加算・減算", func(t *testing.T) {
		check("営業日加算", "2026/01/13", s("2026/01/05"), n(5))
		check("営業日加算", "2026/01/10", s("2026/01/10"), n(0))
		check("営業日減算", "2026/01/05", s("2026/01/13"), n(5))
		check("営業日加算", "2026/01/05", s("2026/01/13"), n(-5))
	})
	t.Run("月末取得", func(t *testing.T) {
		check("月末取得", "2024/02/29", s("2024/02/10"))
		check("月末取得", "2025/02/28", s("2025/02/10"))
		check("月末取得", "2026/12/31", s("2026/12/15"))
	})
	t.Run("月末が営業日でなければ直前の営業日", func(t *testing.T) {
		// 2026/05/31 は日曜 → 5/29（金）
		last := value.ToString(must("月末取得", s("2026/05/10")))
		if last != "2026/05/31" {
			t.Fatalf("月末 = %s", last)
		}
		got := last
		if b, _ := must("営業日", s(last)).Bool(); !b {
			got = value.ToString(must("営業日減算", s(last), n(1)))
		}
		if got != "2026/05/29" {
			t.Errorf("月末の営業日 = %s, want 2026/05/29", got)
		}
	})
	t.Run("祝日述語の回帰", func(t *testing.T) {
		cases := map[string]string{
			"2016/08/11": "true", "2018/12/23": "true", "2018/12/24": "true",
			"2019/02/23": "false", "2019/12/23": "false", "2019/05/06": "true",
			"2020/02/23": "true", "2020/02/24": "true", "2020/07/20": "false",
			"2020/08/11": "false", "2020/10/12": "false", "2021/07/19": "false",
			"2021/08/11": "false", "2021/10/11": "false", "2022/07/18": "true",
			"2023/01/02": "true",
		}
		for d, want := range cases {
			check("祝日", want, s(d))
		}
	})
	t.Run("営業日加減算の境界", func(t *testing.T) {
		check("営業日加算", "2026/01/02", s("2025/12/31"), n(1))
		check("営業日減算", "2025/12/31", s("2026/01/02"), n(1))
		check("営業日加算", "2019/05/07", s("2019/04/26"), n(1))
		check("営業日減算", "2019/04/26", s("2019/05/07"), n(1))
		check("営業日加算", "2026/09/24", s("2026/09/18"), n(1))
		check("営業日加算", "2024/02/29", s("2024/02/28"), n(1))
		check("営業日減算", "2026/01/13", s("2026/01/05"), n(-5))
	})
	t.Run("入力検証のエラー", func(t *testing.T) {
		mustErr := func(cmd string, args ...value.Value) {
			t.Helper()
			if _, err := call(cmd, args...); err == nil {
				t.Errorf("%s(%v): エラーになるべき", cmd, args)
			}
		}
		mustErr("営業日加算", s("2026/01/05"), n(100001))
		mustErr("営業日加算", s("2026/01/05"), n(math.NaN()))
		mustErr("営業日加算", s("2026/01/05"), n(math.Inf(1)))
		mustErr("営業日減算", s("2026/01/05"), n(1.5))
		mustErr("営業日加算", s("2025/02/29"), n(1))
		mustErr("月末取得", s("12:34"))
		mustErr("営業日", s("12:34"))
		mustErr("営業日", s("2015/12/31"))
		mustErr("祝日", s("2100/01/01"))
		mustErr("祝日一覧取得", n(2015))
		mustErr("祝日一覧取得", n(2100))
		mustErr("祝日一覧取得", n(2026.5))
	})
	t.Run("不正な日付はエラー", func(t *testing.T) {
		for _, cmd := range []string{"営業日", "祝日", "月末取得"} {
			if _, err := call(cmd, s("abc")); err == nil {
				t.Errorf("%s: エラーになるべき", cmd)
			}
		}
		for _, cmd := range []string{"営業日加算", "営業日減算"} {
			if _, err := call(cmd, s("abc"), n(1)); err == nil {
				t.Errorf("%s: エラーになるべき", cmd)
			}
		}
	})
}

func itoa(y int) string {
	return value.ToString(value.Number(float64(y)))
}
