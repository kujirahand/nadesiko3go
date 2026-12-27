package parser_test

import (
	"strings"
	"testing"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/ast"
	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/parser"
	"github.com/kujirahand/nadesiko3go/internal/prepare"
)

// 省略可能な引数(OptionalArgs)を持つダミー命令の構文解析テスト。
func parseOptional(t *testing.T, code string) (*ast.Node, error) {
	t.Helper()
	lx := lexer.NewLexer()
	lx.FuncList["試験"] = &lexer.FuncItem{
		Name: "試験", Type: "func",
		Josi:         [][]string{{"を", "の"}, {"の", "で"}, {"で"}},
		OptionalArgs: []bool{false, true, true},
		CompactArgs:  true,
	}
	// 詰め直しなし(OptionalArgsのみ)。位置は助詞どおりに維持される
	lx.FuncList["位置"] = &lexer.FuncItem{
		Name: "位置", Type: "func",
		Josi:         [][]string{{"を"}, {"の"}, {"で"}},
		OptionalArgs: []bool{false, true, true},
	}
	// 可変長引数で末尾が省略可能
	lx.FuncList["可変"] = &lexer.FuncItem{
		Name: "可変", Type: "func",
		Josi:           [][]string{{"を"}, {"で"}},
		OptionalArgs:   []bool{false, true},
		IsVariableJosi: true,
	}
	lx.FuncList["必須"] = &lexer.FuncItem{
		Name: "必須", Type: "func",
		Josi:         [][]string{{"を"}, {"の"}, {"で"}},
		OptionalArgs: []bool{false, false, true},
	}
	raw, err := lexer.Tokenize(prepare.Text(prepare.Convert(code)), 0, "main.nako3")
	if err != nil {
		return nil, err
	}
	tokens, err := lx.ReplaceTokens(raw, true, "main.nako3")
	if err != nil {
		return nil, err
	}
	p := parser.New()
	p.SetFuncList(lx.FuncList)
	p.SetModuleExport(lx.ModuleExport)
	return p.Parse(tokens, "main.nako3")
}

// 最初に見つかる Func ノードを探す。
func findFunc(n *ast.Node, name string) *ast.Node {
	if n == nil {
		return nil
	}
	if n.Type == ast.Func && n.Name == name {
		return n
	}
	for _, b := range n.Blocks {
		if f := findFunc(b, name); f != nil {
			return f
		}
	}
	return nil
}

func TestOptionalArgsFilledWithUndefined(t *testing.T) {
	tests := []struct {
		name string
		code string
	}{
		{"助詞形式で省略", "「a」を試験"},
		{"カッコ形式で1引数", "試験(「a」)"},
		{"カッコ形式で2引数", "試験(「a」,「b」)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, err := parseOptional(t, tt.code)
			if err != nil {
				t.Fatal(err)
			}
			f := findFunc(root, "試験")
			if f == nil {
				t.Fatal("試験の呼び出しが見つかりません")
			}
			if len(f.Blocks) != 3 {
				t.Fatalf("引数の数 = %d, want 3", len(f.Blocks))
			}
			last := f.Blocks[2]
			if last == nil || last.Type != ast.Word || last.Value != "未定義" {
				t.Errorf("第3引数 = %+v, 未定義ノードのはず", last)
			}
		})
	}
}

func TestOptionalArgsRequiredStillErrors(t *testing.T) {
	// 省略不可の第2引数が欠けるカッコ形式は従来どおりエラー
	_, err := parseOptional(t, "必須(「a」)")
	if err == nil || !strings.Contains(err.Error(), "引数") {
		t.Errorf("err = %v, 引数個数のエラーのはず", err)
	}
	// 省略可能な第3引数だけなら補える
	if _, err := parseOptional(t, "必須(「a」,「b」)"); err != nil {
		t.Errorf("必須(a,b) がエラー: %v", err)
	}
}

// 旧形式『Sの ALGで』のようにSが第2引数の助詞を持つ形でも、実値が先頭から詰め直される。
func TestOptionalArgsCompaction(t *testing.T) {
	root, err := parseOptional(t, "「a」の「b」で試験")
	if err != nil {
		t.Fatal(err)
	}
	f := findFunc(root, "試験")
	if f == nil || len(f.Blocks) != 3 {
		t.Fatalf("試験の呼び出しが不正: %+v", f)
	}
	if v, _ := f.Blocks[0].Value.(string); v != "a" {
		t.Errorf("第1引数 = %+v, aのはず", f.Blocks[0])
	}
	if v, _ := f.Blocks[1].Value.(string); v != "b" {
		t.Errorf("第2引数 = %+v, bのはず", f.Blocks[1])
	}
	if last := f.Blocks[2]; last.Type != ast.Word || last.Value != "未定義" {
		t.Errorf("第3引数 = %+v, 未定義のはず", last)
	}
}

// 詰め直しのない関数では、第2引数だけ省略しても第3引数の位置が維持される。
func TestOptionalArgsKeepPositionWithoutCompaction(t *testing.T) {
	root, err := parseOptional(t, "「a」を「c」で位置")
	if err != nil {
		t.Fatal(err)
	}
	f := findFunc(root, "位置")
	if f == nil || len(f.Blocks) != 3 {
		t.Fatalf("位置の呼び出しが不正: %+v", f)
	}
	if v, _ := f.Blocks[0].Value.(string); v != "a" {
		t.Errorf("第1引数 = %+v, aのはず", f.Blocks[0])
	}
	if b := f.Blocks[1]; b.Type != ast.Word || b.Value != "未定義" {
		t.Errorf("第2引数 = %+v, 未定義のはず", b)
	}
	if v, _ := f.Blocks[2].Value.(string); v != "c" {
		t.Errorf("第3引数 = %+v, cのはず", f.Blocks[2])
	}
}

// 可変長引数で末尾が省略可能な関数を引数不足で呼んでも、解析が終了する。
func TestOptionalArgsVariadicTerminates(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		root, err := parseOptional(t, "「a」を可変")
		if err != nil {
			t.Errorf("「a」を可変 がエラー: %v", err)
		} else if f := findFunc(root, "可変"); f == nil || len(f.Blocks) != 1 {
			// 可変長引数の末尾は、値がなければ引数自体を追加しない(『パス結合』などと同じ)
			t.Errorf("可変の呼び出しが不正(引数は「a」1つのはず): %+v", f)
		} else if v, _ := f.Blocks[0].Value.(string); v != "a" {
			t.Errorf("第1引数 = %+v, aのはず", f.Blocks[0])
		}
		_, _ = parseOptional(t, "可変")
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("解析が終了しません(無限ループ)")
	}
}

// カッコ形式の個数エラーは、省略可能な引数がある関数では範囲表記になる。
func TestOptionalArgsParenCountMessage(t *testing.T) {
	_, err := parseOptional(t, "試験()")
	if err == nil || !strings.Contains(err.Error(), "1～3個の引数") {
		t.Errorf("err = %v, 1～3個の範囲表記のはず", err)
	}
	_, err = parseOptional(t, "試験(「a」,「b」,「c」,「d」)")
	if err == nil || !strings.Contains(err.Error(), "引数4個が指定されましたが、1～3個") {
		t.Errorf("err = %v, 1～3個の範囲表記のはず", err)
	}
}
