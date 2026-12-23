package gogen

import (
	"regexp"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/compiler"
	"github.com/kujirahand/nadesiko3go/internal/parser"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// 数値直接呼び出し (numN) のテスト (#604)。引数も戻り値も数値と証明できた
// 関数には、float64 で受け渡す numN を追加生成し、証明できた呼び出し位置では
// m.CallUser を通さず numN を直接呼ぶ。

// generateSourceForTest は code を buildAndRun と同じ手順でコンパイルし、
// 生成したGoソースを文字列で返す。
func generateSourceForTest(t *testing.T, code string) string {
	t.Helper()
	registry := stdlib.NewRegistry()
	tree, err := parser.ParseSource(code, "main.nako3", registry.FuncList())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	prog, err := compiler.Compile(tree, "main.nako3", registry)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	src, err := Generate(prog, Options{})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return string(src)
}

var numFuncHead = regexp.MustCompile(`(?m)^func num(\d+)\(`)

// numFuncBodies は生成ソースから func numN の範囲 (宣言から閉じ括弧まで) を
// 関数番号ごとに切り出す。トップレベルの関数は行頭の "}" で閉じる。
func numFuncBodies(src string) map[string]string {
	out := map[string]string{}
	for _, loc := range numFuncHead.FindAllStringSubmatchIndex(src, -1) {
		idx := src[loc[2]:loc[3]]
		rest := src[loc[0]:]
		end := strings.Index(rest, "\n}\n")
		if end < 0 {
			end = len(rest)
		} else {
			end += len("\n}\n")
		}
		out[idx] = rest[:end]
	}
	return out
}

const numericFibCode = `●(Nの)フィボナッチとは
    もし、N <= 1ならば
        Nを戻す
    ここまで
    ((N - 1)のフィボナッチ) + ((N - 2)のフィボナッチ)を戻す
ここまで
15のフィボナッチを表示
`

// 相互再帰。戻す値を呼び出し結果そのものにすると、呼び出し結果は型推論で
// 数値と証明されないため不適格になる。そこで『+1』『+2』を挟んでいる。
const numericMutualCode = `●(Nの)偶数側とは
    もし、N <= 0ならば
        0を戻す
    ここまで
    ((N - 1)の奇数側) + 1を戻す
ここまで
●(Nの)奇数側とは
    もし、N <= 0ならば
        0を戻す
    ここまで
    ((N - 1)の偶数側) + 2を戻す
ここまで
10の偶数側を表示
9の奇数側を表示
`

// フィボナッチ (再帰・数値のみ) には numN ができ、その中の再帰は
// m.CallUser ではなく numN の直接呼び出しになる。
func TestNumericCallFibonacci(t *testing.T) {
	src := generateSourceForTest(t, numericFibCode)
	bodies := numFuncBodies(src)
	if len(bodies) != 1 {
		t.Fatalf("func num の数 = %d, want 1\n--- source ---\n%s", len(bodies), src)
	}
	for idx, body := range bodies {
		if strings.Contains(body, "m.CallUser") {
			t.Errorf("num%s の中に m.CallUser が残っている\n%s", idx, body)
		}
		if !strings.Contains(body, "num"+idx+"(m, ") {
			t.Errorf("num%s の中に直接呼び出し num%s(m, が無い\n%s", idx, idx, body)
		}
		if !strings.Contains(body, "m.EnterDirectCall()") {
			t.Errorf("num%s が深さ制限 (EnterDirectCall) を引き継いでいない\n%s", idx, body)
		}
	}
	assertMatchesVM(t, "fibonacci", numericFibCode)
}

// 相互再帰する数値関数の組は、両方に numN ができる。
func TestNumericCallMutualRecursion(t *testing.T) {
	src := generateSourceForTest(t, numericMutualCode)
	bodies := numFuncBodies(src)
	if len(bodies) != 2 {
		t.Fatalf("func num の数 = %d, want 2\n--- source ---\n%s", len(bodies), src)
	}
	for idx, body := range bodies {
		if strings.Contains(body, "m.CallUser") {
			t.Errorf("num%s の中に m.CallUser が残っている\n%s", idx, body)
		}
		// 相手側の numN を直接呼んでいる
		called := false
		for other := range bodies {
			if other != idx && strings.Contains(body, "num"+other+"(m, ") {
				called = true
			}
		}
		if !called {
			t.Errorf("num%s が相手側の numN を直接呼んでいない\n%s", idx, body)
		}
	}
	assertMatchesVM(t, "mutual_recursion", numericMutualCode)
}

// 数値と証明できない関数には numN を作らない。
func TestNumericCallNotGenerated(t *testing.T) {
	tests := []struct {
		name string
		code string
	}{
		{"a_文字列引数", "●(Sの)足し算とは\n    (S + 1)を戻す\nここまで\n「あ」の足し算を表示\n"},
		{"b_引数を読む", "●(AとBの)足すとは\n    (引数[0] + 引数[1])を戻す\nここまで\n(1と2の足す)を表示\n"},
		{"c_エラー監視", "●(Nの)監視計算とは\n    X = 0\n    エラー監視\n        X = N + 1\n    エラーならば\n        X = 0\n    ここまで\n    (X + 1)を戻す\nここまで\n3の監視計算を表示\n"},
		{"d_配列", "●(Nの)配列計算とは\n    A = [1, 2, 3]\n    (A[0] + N)を戻す\nここまで\n3の配列計算を表示\n"},
		{"e_文字列を返す", "●(Nの)文字返しとは\n    「値」を戻す\nここまで\n3の文字返しを表示\n"},
		{"f_入れ子関数", "●(Nの)外側計算とは\n    件数 = N\n    ●内側計算とは\n        件数 = 件数 + 1\n        件数で戻る\n    ここまで\n    (内側計算) + 1を戻す\nここまで\n3の外側計算を表示\n"},
		{"g_回数を読む", "●(Nの)回数計算とは\n    (回数 + N)を戻す\nここまで\n3の回数計算を表示\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := generateSourceForTest(t, tc.code)
			if bodies := numFuncBodies(src); len(bodies) != 0 {
				t.Errorf("func num が生成された (%d 個)\n--- source ---\n%s", len(bodies), src)
			}
		})
	}
}

// 無限再帰する数値関数は、numN を通っても一般経路と同じ
// 「関数の呼び出しが深すぎます」のエラーで止まる。
func TestNumericCallDepthLimit(t *testing.T) {
	// 戻す値に『+1』を挟むのは、呼び出し結果そのものを返すと不適格になるため
	const code = "●(Nの)無限計算とは\n    ((N + 1)の無限計算) + 1を戻す\nここまで\n1の無限計算を表示\n"
	const want = "関数の呼び出しが深すぎます"

	// 前提: この関数には numN ができていて、深さ制限を引き継いでいる
	src := generateSourceForTest(t, code)
	bodies := numFuncBodies(src)
	if len(bodies) != 1 {
		t.Fatalf("func num の数 = %d, want 1\n--- source ---\n%s", len(bodies), src)
	}
	for idx, body := range bodies {
		if !strings.Contains(body, "m.EnterDirectCall()") {
			t.Fatalf("num%s が EnterDirectCall を呼んでいない\n%s", idx, body)
		}
	}

	if _, err := vm.RunSource(code, "main.nako3", nil); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("VM のエラー = %v, want %q を含む", err, want)
	}
	if testing.Short() {
		t.Skip("go build/run; skipped under -short")
	}
	_, stderr, exitCode := buildAndRunWithNodelib(t, code)
	if exitCode == 0 {
		t.Errorf("生成コードが終了コード0で終わった (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, want) {
		t.Errorf("生成コードの標準エラー出力 = %q, want %q を含む", stderr, want)
	}
}
