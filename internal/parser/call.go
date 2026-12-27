package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/ast"
	"github.com/kujirahand/nadesiko3go/internal/lexer"
)

// --- 無名関数 ---

func (p *Parser) yMumeiFunc() *ast.Node {
	m := p.peekSourceMap(nil)
	if !p.check(lexer.TypeDefFunc) {
		return nil
	}
	def := p.get()
	var args []*ast.Node
	if p.check(lexer.TypeComma) {
		p.get()
	}
	if p.check("(") { // 関数の引数定義は省略できる
		args = p.yDefFuncReadArgs()
	}
	if p.check(lexer.TypeComma) {
		p.get()
	}

	block := p.yNop()
	isAsyncFn := false
	p.funcLevel++
	p.saveStack()
	backupAsyncFn := p.usedAsyncFn
	p.usedAsyncFn = false
	backupLocalvars := p.localvars // #1746
	p.localvars = map[string]*VarInfo{"それ": {Type: "var", Value: ""}}
	for _, arg := range args {
		if arg == nil || arg.StringValue() == "" {
			continue
		}
		p.localvars[arg.StringValue()] = &VarInfo{Type: "var", Value: ""}
	}
	func() {
		defer func() {
			p.loadStack()
			p.usedAsyncFn = backupAsyncFn
			p.localvars = backupLocalvars
			p.funcLevel--
		}()
		block = p.yBlock()
		isAsyncFn = p.usedAsyncFn
		if !p.check("ここまで") { // #1045
			p.failAt("『ここまで』がありません。『には』構文か無名関数の末尾に『ここまで』が必要です。", m)
		}
		p.get() // skip ここまで
	}()

	end := p.peekSourceMap(nil)
	return &ast.Node{
		Type: ast.FuncObj, Name: "", Args: args, Blocks: []*ast.Node{block},
		Meta: p.metaOf(def), IsExport: false, AsyncFn: isAsyncFn,
		SourceMap: m, End: &end,
	}
}

// --- 関数呼び出し ---

// yCall reads values onto the stack until a statement-level construct or a
// function call consumes them.
func (p *Parser) yCall() *ast.Node {
	if p.isEOF() {
		return nil
	}

	for !p.isEOF() {
		if p.check("ここから") {
			p.get()
		}
		switch {
		case p.check("代入"):
			return p.yDainyu()
		case p.check("定める"):
			return p.ySadameru()
		case p.check("回"):
			return p.yRepeatTime()
		case p.check("間"):
			return p.yWhile()
		case p.check("繰返"), p.check("増繰返"), p.check("減繰返"):
			return p.yFor()
		case p.check("反復"):
			return p.yForEach()
		case p.check("条件分岐"):
			return p.ySwitch()
		case p.check("戻る"):
			return p.yReturn()
		case p.check("増"), p.check("減"):
			return p.yIncDec()
		}

		// C言語風関数
		if p.check2([][]lexer.TokenType{{lexer.TypeFunc, lexer.TypeWord}, {"("}}) {
			if cur := p.peek(0); cur != nil && cur.Josi == "" {
				if t := p.yValue(); t != nil { // yValueでC言語風呼び出しをパースする
					if (t.Type == ast.Func || t.Type == ast.CallValue) && t.Josi == "" && p.check("…") {
						p.pushStack(p.yRange(t))
						continue
					}
					// 呼び出しの直後に演算子が続くときは計算式として読む (#478 / 本家 #2671)
					// 例: INT(3.7)-1を表示, 10にINT(3.7)+1を足して表示
					if (t.Type == ast.Func || t.Type == ast.CallValue) && t.Josi == "" &&
						p.checkTypes(toTokenTypes(operatorList)) {
						calc := p.yGetArgOperator(t)
						// 『(式)ならば』の条件として使う場合は、ySentence が戻り値を見るのでそのまま返す
						if p.check("ならば") {
							return calc
						}
						// それ以外はスタックに積んで読み続ける。計算結果に助詞が
						// 付いている場合も、後続の関数が消費する。最後まで消費
						// されなければ、通常の計算文と同じく「不完全な文」になる
						p.pushStack(calc)
						if p.check(lexer.TypeComma) {
							p.get()
						}
						continue
					}
					if t.Type == ast.Func && (t.Josi == "" || slices.Contains(RenbunJosi, t.Josi)) {
						t.Josi = ""
						return t // 関数なら値とする
					}
					p.pushStack(t)
				}
				if p.check(lexer.TypeComma) {
					p.get()
				}
				continue
			}
		}

		// なでしこ式関数
		if p.check(lexer.TypeFunc) {
			r := p.yCallFunc()
			if r == nil {
				continue
			}
			if p.check("…") {
				p.pushStack(p.yRange(r))
				continue
			}
			if p.check("間") { // 「〜する間」の形ならスタックに積む
				p.pushStack(r)
				continue
			}
			if !p.checkTypes(toTokenTypes(operatorList)) {
				return r // 関数呼び出しの後に演算子がないのでそのまま戻す
			}
			// 四則演算や比較演算があった場合、計算する
			calc := p.yGetArgOperator(r)
			// 『(式)ならば』の条件として使う場合は、呼び出し元が戻り値を見るのでそのまま返す (#527)
			if p.check("ならば") && calc.Josi == "" && len(p.stack) == 0 {
				return calc
			}
			p.pushStack(calc)
			continue
		}

		// 値のとき → スタックに載せる
		if t := p.yGetArg(); t != nil {
			p.pushStack(t)
			continue
		}
		break
	}

	// 助詞が余ってしまった場合
	if len(p.stack) > 0 {
		// 『もし、Aの要素数が2ならば』のように、関数呼び出し結果に助詞『が』が付き
		// その後に比較対象の値が1つ続いて『ならば』が来る場合は等価比較として扱う (#527)
		if p.check("ならば") && len(p.stack) == 2 && p.stack[0].Josi == "が" && p.stack[1].Josi == "" {
			lhs := p.stack[0]
			rhs := p.stack[1]
			p.stack = p.stack[:0]
			end := p.peekSourceMap(nil)
			return &ast.Node{
				Type:      ast.Op,
				Operator:  "eq",
				Blocks:    []*ast.Node{lhs, rhs},
				SourceMap: lhs.SourceMap,
				End:       &end,
			}
		}
		if p.isReadingCalc {
			return p.popStack(nil)
		}
		parts := make([]string, 0, len(p.stack))
		for _, n := range p.stack {
			parts = append(parts, nodeToStr(n, 0, ""))
		}
		msg := fmt.Sprintf("不完全な文です。%sが解決していません。", strings.Join(parts, "、"))
		// 各ノードについて、更に詳細な情報があるなら表示する
		for _, n := range p.stack {
			d0 := nodeToStr(n, 0, "")
			d1 := nodeToStr(n, 1, "")
			if d0 != d1 {
				msg += fmt.Sprintf("%sは%sとして使われています。", d0, d1)
			}
		}
		p.failNode(msg, p.stack[0])
	}
	return p.popStack([]string{})
}

// yCallFunc reads a nadesiko-style function call, taking its arguments off the
// stack by their particles.
func (p *Parser) yCallFunc() *ast.Node {
	m := p.peekSourceMap(nil)
	t := p.get()
	if t == nil {
		return nil
	}
	f := p.metaOf(t)
	funcName := t.StringValue()

	// (関数)には ... 構文 (#66)
	var funcObj *ast.Node
	if t.Josi == "には" {
		func() {
			defer func() {
				if r := recover(); r != nil {
					se, ok := r.(syntaxError)
					if !ok {
						panic(r)
					}
					p.failToken(fmt.Sprintf(
						"『%sには...』で無名関数の定義で以下の間違いがあります。\n%s", funcName, se.err.Error()), t)
				}
			}()
			funcObj = p.yMumeiFunc()
		}()
		if funcObj == nil {
			p.failToken("『Fには』構文がありましたが、関数定義が見当たりません。", t)
		}
	}
	if f == nil {
		p.failToken("関数の定義でエラー。", t)
	}

	// 最近使った関数を記録する(余剰エラーの報告に使う)
	recent := *f
	recent.Name = funcName
	p.recentlyCalledFunc = append(p.recentlyCalledFunc, &recent)

	if f.AsyncFn {
		p.usedAsyncFn = true
	}

	// 関数の引数を取り出す
	var args []*ast.Node
	nullCount, valueCount := 0, 0
	// 各引数が実値(argValue)・省略可能な未定義補完(argOmitted)・必須の欠落補完(argMissing)のどれか
	var argKinds []int
	// 省略可能な引数を持つ関数だけ、拾う前のスタックと各引数の元の位置を記録する
	hasOptional := len(f.OptionalArgs) > 0
	var stackSnapshot []*ast.Node
	var argPos []int
	if hasOptional {
		stackSnapshot = append([]*ast.Node(nil), p.stack...)
	}
	for i := len(f.Josi) - 1; i >= 0; i-- {
		for {
			kind := argValue
			// スタックから任意の助詞を持つ値を一つ取り出す。助詞がなければ末尾から得る。
			popArg := p.popStack(f.Josi[i])
			pos := -1
			if popArg != nil {
				valueCount++
				if hasOptional {
					pos = nodeIndex(stackSnapshot, popArg)
				}
			} else if f.IsVariableJosi && i == len(f.Josi)-1 {
				// 可変長引数の最後の引数は、拾えなくなったらそこで打ち切る
				break
			} else if isOptionalArg(f, i) && funcObj == nil && !isFuncPointerArg(f, i) {
				// 省略可能な引数は「それ」ではなく未定義で補う(不足エラーにも数えない)。
				// 『には』の無名関数や関数ポインタ引数の補完は従来の経路を優先する。
				popArg = undefinedArgNode(m)
				kind = argOmitted
			} else {
				nullCount++
				popArg = funcObj
				kind = argMissing
			}
			// 参照渡しの引数なら func_pointer に変える(未定義補完した引数は対象外)
			if popArg != nil && kind != argOmitted && isFuncPointerArg(f, i) {
				if popArg.Type == ast.Func {
					popArg.Type = ast.FuncPointer
				} else {
					varname := fmt.Sprintf("%d番目の引数", i+1)
					if i < len(f.VarNames) {
						varname = f.VarNames[i]
					}
					p.failToken(fmt.Sprintf(
						"関数『%s』の引数『%s』には関数オブジェクトが必要です。", funcName, varname), t)
				}
			}
			// 引数がなければ変数「それ」で補完する
			if popArg == nil {
				popArg = &ast.Node{Type: ast.Word, Value: "それ", SourceMap: m, End: &m}
			}
			args = append([]*ast.Node{popArg}, args...)
			if hasOptional {
				argKinds = append([]int{kind}, argKinds...)
				argPos = append([]int{pos}, argPos...)
			}
			if i < len(f.Josi)-1 || !f.IsVariableJosi {
				break
			}
		}
	}
	if hasOptional && f.CompactArgs && canRepairArgs(f, funcObj != nil) && len(args) == len(f.Josi) {
		// 詰め直し専用の印がある関数だけ、助詞を考慮して引数を修復する
		// (助詞が重なる旧形式への対処と、外側の命令の引数を奪わない修復)
		p.repairArgs(f, args, argKinds, argPos, stackSnapshot, m)
		nullCount, valueCount = 0, 0
		for _, k := range argKinds {
			switch k {
			case argMissing:
				nullCount++
			case argValue:
				valueCount++
			}
		}
	}
	// 補完が2つ以上必要ならエラーにする
	if nullCount >= 2 && (valueCount > 0 || t.Josi == "" || slices.Contains(RenbunJosi, t.Josi)) {
		p.failToken(fmt.Sprintf("関数『%s』の引数が不足しています。", funcName), t)
	}
	p.UsedFuncs[funcName] = true

	end := p.peekSourceMap(nil)
	funcNode := &ast.Node{
		Type: ast.Func, Name: funcName, Blocks: args, Meta: f, Josi: t.Josi,
		AsyncFn: f.AsyncFn, SourceMap: m, End: &end,
	}

	switch funcNode.Name {
	case "プラグイン名設定": // ここでスコープが変わる (#1112)
		if len(args) > 0 && args[0] != nil {
			fname := literalToStr(args[0].Value)
			if fname == "メイン" {
				fname = args[0].File
			}
			p.NamespaceStack = append(p.NamespaceStack, p.ModName)
			p.isExportStack = append(p.isExportStack, p.isExportDefault)
			p.ModName = lexer.FilenameToModName(fname)
			p.ModList = append(p.ModList, p.ModName)
		}
	case "名前空間ポップ": // (#1409)
		if n := len(p.NamespaceStack); n > 0 {
			p.ModName = p.NamespaceStack[n-1]
			p.NamespaceStack = p.NamespaceStack[:n-1]
		}
		if n := len(p.isExportStack); n > 0 {
			p.isExportDefault = p.isExportStack[n-1]
			p.isExportStack = p.isExportStack[:n-1]
		}
	}

	if t.Josi == "" { // 言い切りならそこで一度切る
		return funcNode
	}
	if slices.Contains(RenbunJosi, t.Josi) { // 「**して、**」の場合も一度切る
		if p.isReadingCalc && t.Josi == "には" {
			funcNode.Josi = ""
		} else {
			funcNode.Josi = "して"
		}
		return funcNode
	}
	// 続き
	p.pushStack(funcNode)
	return nil
}

// metaOf returns the function definition a token refers to.
//
// A name can also be a variable, and a variable holding a function has no
// signature to check arguments against, so only a function entry counts.
func (p *Parser) metaOf(t *lexer.Token) *lexer.FuncItem {
	if t == nil {
		return nil
	}
	if item, ok := p.FuncList[t.StringValue()]; ok && item.Type == "func" {
		return item
	}
	return nil
}

func toTokenTypes(names []string) []lexer.TokenType {
	out := make([]lexer.TokenType, 0, len(names))
	for _, n := range names {
		out = append(out, lexer.TokenType(n))
	}
	return out
}
