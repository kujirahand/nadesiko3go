package parser

import (
	"github.com/kujirahand/nadesiko3go/internal/ast"
	"github.com/kujirahand/nadesiko3go/internal/lexer"
)

// --- 繰り返しと条件分岐の各構文 ---

// yRepeatTime reads 『N回…ここまで』.
func (p *Parser) yRepeatTime() *ast.Node {
	m := p.peekSourceMap(nil)
	if !p.check("回") {
		return nil
	}
	p.get() // skip '回'
	if p.check(lexer.TypeComma) {
		p.get()
	}
	if p.check("繰返") { // 『N回、繰り返す』 (#924)
		p.get()
	}
	num := p.popStack([]string{})
	if num == nil {
		end := p.peekSourceMap(nil)
		num = &ast.Node{Type: ast.Word, Value: "それ", SourceMap: m, End: &end}
	}
	block := p.yNop()
	if p.check(lexer.TypeComma) {
		p.get()
	}
	multiline := false
	if p.check("ここから") {
		p.get()
		multiline = true
	} else if p.check(lexer.TypeEOL) {
		multiline = true
	}
	if multiline {
		block = p.yBlock()
		if p.check("ここまで") {
			p.get()
		} else {
			p.failAt("『ここまで』がありません。『回』...『ここまで』を対応させてください。", m)
		}
	} else if b := p.ySentence(); b != nil {
		block = b
	}
	end := p.peekSourceMap(nil)
	return &ast.Node{Type: ast.RepeatTimes, Blocks: []*ast.Node{num, block}, SourceMap: m, End: &end}
}

// yWhile は『(条件)の間…ここまで』文を解析する。
func (p *Parser) yWhile() *ast.Node {
	m := p.peekSourceMap(nil)
	if !p.check("間") {
		return nil
	}
	expr := p.popStack(nil)
	return p.yWhileBody(expr, m)
}

// yZuttoWhile は『ずっと（比較式）の間…ここまで』文を解析する (#526 / 本家 #2694)。
func (p *Parser) yZuttoWhile() *ast.Node {
	m := p.peekSourceMap(nil)
	if !p.check(lexer.TypeZutto) {
		return nil
	}
	p.get() // 'ずっと' を消費
	for p.check(lexer.TypeComma) {
		p.get()
	}
	if p.check("間") || p.check(lexer.TypeEOL) || p.isEOF() ||
		(p.check(lexer.TypeWord) && p.peek(0) != nil && p.peek(0).StringValue() == "の" && p.peek(1) != nil && p.peek(1).Type == "間") {
		p.failAt("『ずっと』文で条件がありません。", m)
	}
	// 代入文(yLet)を経由せず式として解析することで '=' を比較演算子として扱う
	expr := p.yGetArg()
	if expr == nil {
		p.failAt("『ずっと』文の条件式に間違いがあります。", m)
	}
	if p.check("間") {
		return p.yWhileBody(expr, m)
	}
	if p.check(lexer.TypeEOL) || p.isEOF() {
		p.failAt("『ずっと』文に『間』がありません。", m)
	}
	// なでしこ式関数呼び出しを含む条件式(例: ずっと iが3未満の間)に対応
	p.pushStack(expr)
	res := p.yCall()
	if res != nil && res.Type == ast.While {
		return res
	}
	p.failAt("『ずっと』文に『間』がありません。", m)
	return nil
}

// yWhileBody は「間」以降のブロックを解析して ast.While ノードを生成する。
func (p *Parser) yWhileBody(expr *ast.Node, m ast.SourceMap) *ast.Node {
	p.get() // '間' を消費
	for p.check(lexer.TypeComma) {
		p.get()
	}
	if p.check("繰返") { // #927
		p.get()
	}
	if expr == nil {
		p.failAt("『間』で条件がありません。", m)
	}
	if p.check(lexer.TypeComma) {
		p.get()
	}
	if !p.checkTypes([]lexer.TokenType{"ここから", lexer.TypeEOL}) {
		p.failAt("『間』の直後は改行が必要です", m)
	}
	block := p.yBlock()
	if p.check("ここまで") {
		p.get()
	} else {
		p.failAt("『ここまで』がありません。『間』...『ここまで』を対応させてください。", m)
	}
	end := p.peekSourceMap(nil)
	return &ast.Node{Type: ast.While, Blocks: []*ast.Node{expr, block}, SourceMap: m, End: &end}
}

// yAtohantei reads the loop that tests its condition after the body (#1147).
func (p *Parser) yAtohantei() *ast.Node {
	m := p.peekSourceMap(nil)
	if p.check("後判定") {
		p.get()
	}
	if p.check("繰返") {
		p.get()
	}
	if p.check("ここから") {
		p.get()
	}
	block := p.yBlock()
	if p.check("ここまで") {
		p.get()
	}
	if p.check(lexer.TypeComma) {
		p.get()
	}
	cond := p.yGetArg()
	bUntil := false
	if t := p.peek(0); t != nil && literalToStr(t.Value) == "なる" && (t.Josi == "まで" || t.Josi == "までの") {
		p.get() // skip なるまで
		bUntil = true
	}
	if p.check("間") {
		p.get()
	}
	end := p.peekSourceMap(nil)
	if bUntil { // 条件を反転する
		cond = &ast.Node{Type: ast.Not, Operator: "not", Blocks: []*ast.Node{cond}, SourceMap: m, End: &end}
	}
	if cond == nil {
		cond = &ast.Node{Type: ast.Number, Value: 1.0, SourceMap: m, End: &end}
	}
	return &ast.Node{Type: ast.Atohantei, Blocks: []*ast.Node{cond, block}, SourceMap: m, End: &end}
}

// yFor reads 『AからBまで繰り返す』 and its counting variants.
func (p *Parser) yFor() *ast.Node {
	const errorForArguments = "『繰り返す』文でAからBまでの指定がありません。"
	flagDown := true // AからBまでの時、A>=Bを許容するかどうか
	flagUp := true   // AからBまでの時、A<=Bを許容するかどうか
	loopDirection := ""
	m := p.peekSourceMap(nil)
	if !p.check("繰返") && !p.check("増繰返") && !p.check("減繰返") {
		return nil
	}
	kurikaesu := p.get() // skip 繰り返す
	kurikaesuType := kurikaesu.Type

	// スタックに(増や|減ら)してがある？
	if n := len(p.stack); n > 0 {
		incdec := p.stack[n-1]
		if incdec.Type == ast.Word && (incdec.StringValue() == "増" || incdec.StringValue() == "減") {
			p.stack = p.stack[:n-1]
			if incdec.StringValue() == "増" {
				flagDown = false
				kurikaesuType = "増繰返"
			} else {
				flagUp = false
				kurikaesuType = "減繰返"
			}
		}
	}

	vInc := p.yNop()
	if kurikaesuType == "増繰返" || kurikaesuType == "減繰返" {
		if v := p.popStack([]string{"ずつ"}); v != nil {
			vInc = v
		}
		if kurikaesuType == "増繰返" {
			flagDown = false
			loopDirection = "up"
		} else {
			flagUp = false
			loopDirection = "down"
		}
	}
	vTo := p.popStack([]string{"まで", "を"}) // 範囲オブジェクトの場合もある
	vFrom := p.popStack([]string{"から"})
	if vFrom == nil {
		vFrom = p.yNop()
	}
	vWord := p.popStack([]string{"を", "で"})
	wordStr := ""
	if vWord != nil {
		if vWord.Type != ast.Word {
			p.failNode("『(変数名)をAからBまで繰り返す』で指定してください。", vWord)
		}
		wordStr = vWord.StringValue()
	}
	if vTo == nil {
		// 『AからBの範囲を繰り返す』構文のとき (#1704)
		p.failToken(errorForArguments, kurikaesu)
	}

	if p.check(lexer.TypeComma) {
		p.get()
	}
	multiline := false
	if p.check("ここから") {
		multiline = true
		p.get()
	} else if p.check(lexer.TypeEOL) {
		multiline = true
		p.get()
	}
	block := p.yNop()
	if multiline {
		block = p.yBlock()
		if p.check("ここまで") {
			p.get()
		} else {
			p.failAt("『ここまで』がありません。『繰り返す』...『ここまで』を対応させてください。", m)
		}
	} else if b := p.ySentence(); b != nil {
		block = b
	}

	end := p.peekSourceMap(nil)
	return &ast.Node{
		Type: ast.For, Blocks: []*ast.Node{vFrom, vTo, vInc, block},
		FlagDown: flagDown, FlagUp: flagUp, LoopDirection: loopDirection, Word: wordStr,
		SourceMap: m, End: &end,
	}
}

func (p *Parser) yReturn() *ast.Node {
	m := p.peekSourceMap(nil)
	if !p.check("戻る") {
		return nil
	}
	p.get() // skip '戻る'
	v := p.popStack([]string{"で", "を"})
	if v == nil {
		v = p.yNop()
	}
	if len(p.stack) > 0 {
		p.failAt("『戻』文の直前に未解決の引数があります。『(式)を戻す』のように式をカッコで括ってください。", m)
	}
	end := p.peekSourceMap(nil)
	return &ast.Node{Type: ast.Return, Blocks: []*ast.Node{v}, SourceMap: m, End: &end}
}

// yForEach reads 『(配列)を反復』.
func (p *Parser) yForEach() *ast.Node {
	m := p.peekSourceMap(nil)
	if !p.check("反復") {
		return nil
	}
	p.get() // skip '反復'
	for p.check(lexer.TypeComma) {
		p.get()
	}
	target := p.popStack([]string{"を"})
	if target == nil {
		target = p.yNop() // nop なら「それ」の値が使われる
	}
	name := p.popStack([]string{"で"})
	wordStr := ""
	if name != nil {
		if name.Type != ast.Word {
			p.failAt("『(変数名)で(配列)を反復』で指定してください。", m)
		}
		wordStr = name.StringValue()
	}
	block := p.yNop()
	multiline := false
	if p.check("ここから") {
		multiline = true
		p.get()
	} else if p.check(lexer.TypeEOL) {
		multiline = true
	}
	if multiline {
		block = p.yBlock()
		if p.check("ここまで") {
			p.get()
		} else {
			p.failAt("『ここまで』がありません。『反復』...『ここまで』を対応させてください。", m)
		}
	} else if b := p.ySentence(); b != nil {
		block = b
	}
	end := p.peekSourceMap(nil)
	return &ast.Node{
		Type: ast.Foreach, Word: wordStr, Blocks: []*ast.Node{target, block},
		SourceMap: m, End: &end,
	}
}

// ySwitch reads 『(値)で条件分岐』.
//
// blocks[0] is the value, blocks[1] the 違えば block, then each case
// contributes its condition and body as a pair.
func (p *Parser) ySwitch() *ast.Node {
	m := p.peekSourceMap(nil)
	if !p.check("条件分岐") {
		return nil
	}
	joukenbunki := p.get() // skip '条件分岐'
	eol := p.get()
	if eol == nil {
		return nil
	}
	expr := p.popStack([]string{"で"})
	if expr == nil {
		p.failToken("『(値)で条件分岐』のように記述してください。", joukenbunki)
	}
	if eol.Type != lexer.TypeEOL {
		p.failToken("『条件分岐』の直後は改行してください。", joukenbunki)
	}

	blocks := []*ast.Node{expr, p.yNop()} // blocks[1] は後で 違えば に差し替える
	for !p.isEOF() {
		if p.check(lexer.TypeEOL) {
			p.get()
			continue
		}
		if p.check("ここまで") {
			p.get()
			break
		}
		if t := p.peek(0); t != nil && t.Type == "違えば" {
			p.get() // skip 違えば
			if p.check(lexer.TypeComma) {
				p.get()
			}
			defaultBlock := p.yBlock()
			if p.check("ここまで") {
				p.get() // 違えばとペアの ここまで
			}
			for p.check(lexer.TypeEOL) {
				p.get()
			}
			if p.check("ここまで") {
				p.get() // 条件分岐の ここまで
			}
			blocks[1] = defaultBlock
			break
		}
		cond := p.yValue()
		if cond == nil {
			p.failToken("『条件分岐』は『(条件)ならば〜ここまで』と記述してください。", joukenbunki)
		}
		naraba := p.get()
		if naraba == nil || naraba.Type != "ならば" {
			p.failToken("『条件分岐』で条件は＊＊ならばと記述してください。", joukenbunki)
		}
		if p.check(lexer.TypeComma) {
			p.get()
		}
		condBlock := p.yBlock()
		if t := p.peek(0); t != nil && t.Type == "ここまで" {
			p.get()
		}
		blocks = append(blocks, cond, condBlock)
	}

	end := p.peekSourceMap(nil)
	return &ast.Node{
		Type: ast.Switch, Blocks: blocks, CaseCount: len(blocks)/2 - 1,
		SourceMap: m, End: &end,
	}
}
