package vm_test

import "testing"

// Issue #602: IndexSetAt と Return 融合の実行結果が、融合前と一致すること。

func TestIssue602Sieve(t *testing.T) {
	code := "●(上限までの)素数個数計算とは\n\tもし、上限 < 2ならば\n\t\t0を戻す\n\tここまで\n\t合成数 = []\n\t候補 = 2\n\t((候補 * 候補) <= 上限)の間\n\t\tもし、合成数[候補] != 1ならば\n\t\t\t倍数 = 候補 * 候補\n\t\t\t(倍数 <= 上限)の間\n\t\t\t\t合成数[倍数] = 1\n\t\t\t\t倍数 = 倍数 + 候補\n\t\t\tここまで\n\t\tここまで\n\t\t候補 = 候補 + 1\n\tここまで\n\t個数 = 0\n\tI = 2\n\t(I <= 上限)の間\n\t\tもし、合成数[I] != 1ならば\n\t\t\t個数 = 個数 + 1\n\t\tここまで\n\t\tI = I + 1\n\tここまで\n\t個数を戻す\nここまで\n(100までの素数個数計算)を表示"
	if got, want := run(t, code), "25"; got != want {
		t.Errorf("sieve(100) = %q, want %q", got, want)
	}
}

func TestIssue602QuickSortSwap(t *testing.T) {
	code := "A=[5,2,9,1,7]\nI=0\nJ=4\nT=A[I]\nA[I]=A[J]\nA[J]=T\nAを表示"
	if got, want := run(t, code), "7,2,9,1,5"; got != want {
		t.Errorf("swap = %q, want %q", got, want)
	}
	// 添字代入の値が添字読み出し (IndexGet) のときは融合されなくても結果は同じ
	code2 := "●(Nの)フィボとは\n\tもしN<=1ならばNで戻る\n\t(((N-1)のフィボ)+((N-2)のフィボ))で戻る\nここまで\n(20のフィボ)を表示"
	if got, want := run(t, code2), "6765"; got != want {
		t.Errorf("fib(20) = %q, want %q", got, want)
	}
}

func TestIssue602IndexSetSemantics(t *testing.T) {
	tests := []struct{ code, want string }{
		// 辞書への代入
		{"D={}\nK=「x」\nD[K]=3\nD[「x」]を表示", "3"},
		// 配列を伸ばす代入
		{"A=[1]\nA[4]=5\nAの要素数を表示", "5"},
		// 文字列キー (プロパティ) への代入
		{"A=[1,2]\nA[「p」]=8\nA[「p」]を表示", "8"},
		// 負の添字は配列要素にならない (従来の storeOne の意味論)
		{"A=[1,2]\nI=0-1\nA[I]=9\nAを表示", "1,2"},
	}
	for _, tt := range tests {
		if got := run(t, tt.code); got != tt.want {
			t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
		}
	}
}
