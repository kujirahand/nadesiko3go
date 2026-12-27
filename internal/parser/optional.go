package parser

import (
	"slices"

	"github.com/kujirahand/nadesiko3go/internal/ast"
	"github.com/kujirahand/nadesiko3go/internal/lexer"
)

// isOptionalArg は関数fのi番目の引数が省略可能かを返す。
func isOptionalArg(f *lexer.FuncItem, i int) bool {
	return f != nil && i >= 0 && i < len(f.OptionalArgs) && f.OptionalArgs[i]
}

// isFuncPointerArg は関数fのi番目の引数が関数ポインタで受け取る引数かを返す。
func isFuncPointerArg(f *lexer.FuncItem, i int) bool {
	return f != nil && i >= 0 && i < len(f.FuncPointers) && f.FuncPointers[i] != ""
}

// requiredArgCount は末尾に連続する省略可能な引数を除いた、必須の引数の個数を返す。
func requiredArgCount(f *lexer.FuncItem) int {
	n := len(f.Josi)
	for n > 0 && isOptionalArg(f, n-1) {
		n--
	}
	return n
}

// undefinedArgNode は省略された引数を補う「未定義」ノードを作る。
func undefinedArgNode(m ast.SourceMap) *ast.Node {
	return &ast.Node{Type: ast.Word, Value: "未定義", SourceMap: m, End: &m}
}

// 引数の埋まり方の種類(yCallFuncの詰め直しで使う)
const (
	argValue   = iota // 実値が入った
	argOmitted        // 省略可能で未定義を補った
	argMissing        // 必須なのに欠落し「それ」等で補った
)

// canRepairArgs は、省略可能な引数の修復・詰め直しを行ってよい関数かを返す。
// 『には』構文・可変長引数・関数ポインタ引数を持つ関数では位置を触らない。
func canRepairArgs(f *lexer.FuncItem, hasFuncObj bool) bool {
	if f == nil || len(f.OptionalArgs) == 0 || hasFuncObj || f.IsVariableJosi {
		return false
	}
	for _, fp := range f.FuncPointers {
		if fp != "" {
			return false
		}
	}
	return true
}

// nodeIndex はスナップショット内でのノードの位置を返す(なければ-1)。
func nodeIndex(snapshot []*ast.Node, n *ast.Node) int {
	for i, s := range snapshot {
		if s == n {
			return i
		}
	}
	return -1
}

// josiMatches は実値ノードの助詞が引数スロットの助詞リストに合うかを返す(popStackと同じ規則)。
func josiMatches(josiList []string, n *ast.Node) bool {
	return len(josiList) == 0 || slices.Contains(josiList, n.Josi)
}

// emptyArgNode は空きスロットiを埋めるノードと種類を返す。
// 省略可能なら未定義(argOmitted)、必須なら「それ」(argMissing)。
func emptyArgNode(f *lexer.FuncItem, i int, m ast.SourceMap) (*ast.Node, int) {
	if isOptionalArg(f, i) {
		return undefinedArgNode(m), argOmitted
	}
	return &ast.Node{Type: ast.Word, Value: "それ", SourceMap: m, End: &m}, argMissing
}

// compactByJosi は手順A「助詞に合う末尾までの詰め直し」を1回行い、行ったかを返す。
//
// 空きスロットj(argOmitted/argMissing)について、j+1から最後尾までがすべて実値で、
// 各実値の助詞が1つ前のスロットの助詞リストに含まれるとき、その実値の並びを1つ左へ詰める。
// 最後尾は空きになる。最後尾が空きのとき(実値が途中で途切れるとき)は何もしない。
func compactByJosi(f *lexer.FuncItem, args []*ast.Node, kinds, pos []int, m ast.SourceMap) bool {
	n := len(args)
	for j := 0; j < n-1; j++ {
		if kinds[j] == argValue {
			continue
		}
		ok := true
		for k := j + 1; k < n; k++ {
			if kinds[k] != argValue || !josiMatches(f.Josi[k-1], args[k]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		for k := j; k < n-1; k++ {
			args[k], kinds[k], pos[k] = args[k+1], kinds[k+1], pos[k+1]
		}
		args[n-1], kinds[n-1] = emptyArgNode(f, n-1, m)
		pos[n-1] = -1
		return true
	}
	return false
}

// returnReversedArg は手順B「逆転した引数の返却」を1回行い、行ったかを返す。
//
// 実値同士で、後ろの引数が前の引数より小さい元のスタック位置のノードを取っていたら、
// 後ろの引数のノードをスナップショットの順序を保つ位置でスタックへ戻し、そのスロットを空きにする。
// 例: 『「a」で「hello」を「md5」でハッシュ値計算を区切』では、引数が外側の『区切』向けの「a」を奪う。
func (p *Parser) returnReversedArg(f *lexer.FuncItem, args []*ast.Node, kinds, pos []int, snapshot []*ast.Node, m ast.SourceMap) bool {
	for j := range args {
		if kinds[j] != argValue {
			continue
		}
		for k := 0; k < j; k++ {
			if kinds[k] != argValue || pos[j] >= pos[k] {
				continue
			}
			at := len(p.stack)
			for i, s := range p.stack {
				if nodeIndex(snapshot, s) > pos[j] {
					at = i
					break
				}
			}
			p.stack = append(p.stack, nil)
			copy(p.stack[at+1:], p.stack[at:])
			p.stack[at] = args[j]
			args[j], kinds[j] = emptyArgNode(f, j, m)
			pos[j] = -1
			return true
		}
	}
	return false
}

// repairArgs は引数を拾い終えた直後のスロット列を、助詞を考慮して修復する。
//
// 手順A(compactByJosi)が効く間は繰り返す。手順B(returnReversedArg)は、
// 手順Aが1回も効いておらず、かつ全スロットが実値(argValue)で埋まっているときにだけ行い、
// その後は手順Aからやり直す。詰め直しで助詞の合う位置へ移った引数は正当な配置として扱うため、
// 手順Aが効いた後や空きスロットが残る間は、元のスタック位置の逆転を見て手順Bを行わない。
// 無限ループを避けるため繰り返し回数に上限を付ける。
func (p *Parser) repairArgs(f *lexer.FuncItem, args []*ast.Node, kinds, pos []int, snapshot []*ast.Node, m ast.SourceMap) {
	if len(kinds) != len(args) || len(pos) != len(args) || len(f.Josi) != len(args) {
		return
	}
	compacted := false
	for limit := len(args)*len(args)*4 + 16; limit > 0; limit-- {
		if compactByJosi(f, args, kinds, pos, m) {
			compacted = true
			continue
		}
		if compacted || !allArgValues(kinds) {
			return
		}
		if !p.returnReversedArg(f, args, kinds, pos, snapshot, m) {
			return
		}
	}
}

// allArgValues は全スロットが実値(argValue)で埋まっているかを返す。
func allArgValues(kinds []int) bool {
	for _, k := range kinds {
		if k != argValue {
			return false
		}
	}
	return true
}

// padOptionalArgs はカッコ形式の呼び出しで、末尾の省略可能な引数が
// 足りない分を未定義ノードで補う。省略不可の引数が欠ける場合は何もしない
// (呼び出し側の個数チェックで従来どおりエラーになる)。
func padOptionalArgs(f *lexer.FuncItem, args []*ast.Node, m ast.SourceMap) []*ast.Node {
	if f == nil || f.IsVariableJosi || len(args) >= len(f.Josi) {
		return args
	}
	for i := len(args); i < len(f.Josi); i++ {
		if !isOptionalArg(f, i) {
			return args
		}
	}
	for i := len(args); i < len(f.Josi); i++ {
		args = append(args, undefinedArgNode(m))
	}
	return args
}
