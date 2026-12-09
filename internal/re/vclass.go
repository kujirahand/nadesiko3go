package re

import "strings"

// VClassSyntaxError は、v の文字クラス内で使えない未エスケープの記号を表す。
// 集合演算の UnsupportedVSetError や完全な UnicodeSets 構文検証とは別。
type VClassSyntaxError struct {
	Token string
}

func (e *VClassSyntaxError) Error() string {
	return "vフラグの文字クラスの構文が正しくありません（エスケープされていない記号『" + e.Token + "』）"
}

// checkVClassPunctuation は元のパターンを走査し、限定した記号だけを検証する。
// ECMAScript の ClassSetReservedDoublePunctuator のうち && は #401 が扱う。
// [ と ] は境界、- は範囲や差集合にも使うため、一律には拒否しない。
func checkVClassPunctuation(pattern string) error {
	const doubled = "!#$%*+,.:;<=>?@^\x60~"
	const bare = "(){}/|"
	depth := 0
	for i := 0; i < len(pattern); {
		c := pattern[i]
		switch c {
		case '\\':
			i = vClassEscapeEnd(pattern, i)
			continue
		case '[':
			depth++
			i++
			// 先頭の ^ は否定記号で、二重の ^ の一部ではない。
			if i < len(pattern) && pattern[i] == '^' {
				i++
			}
			continue
		case ']':
			if depth > 0 {
				depth--
			}
		default:
			if depth > 0 {
				if strings.IndexByte(bare, c) >= 0 {
					return &VClassSyntaxError{Token: pattern[i : i+1]}
				}
				if i+1 < len(pattern) && c == pattern[i+1] && strings.IndexByte(doubled, c) >= 0 {
					return &VClassSyntaxError{Token: pattern[i : i+2]}
				}
			}
		}
		i++
	}
	return nil
}

// vClassEscapeEnd はエスケープの次の位置を返す。波括弧付きのコードポイントや
// Unicode プロパティは一まとまりで飛ばし、括弧を文字クラスの記号と誤認しない。
// Go の \x{...} もこれまでどおり正規表現エンジンに渡す。
func vClassEscapeEnd(pattern string, start int) int {
	end := min(start+2, len(pattern))
	if end >= len(pattern) || pattern[end] != '{' {
		return end
	}
	kind := pattern[start+1]
	switch kind {
	case 'u', 'x', 'p', 'P':
	default:
		return end
	}
	for i := end + 1; i < len(pattern); i++ {
		c := pattern[i]
		if c == '}' && i > end+1 {
			return i + 1
		}
		digit := '0' <= c && c <= '9'
		if kind == 'u' || kind == 'x' {
			if !(digit || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
				break
			}
		} else if !(digit || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '_' || c == '=') {
			break
		}
	}
	return end
}
