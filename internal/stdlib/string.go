package stdlib

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

// stringImpls returns the plugin_system_string commands.
//
// Every command that counts or slices characters works in runes, matching the
// Array.from-based implementation on the TypeScript side (AGENTS.md §5).
func stringImpls(m map[string]Impl) {
	m["文字数"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.Number(float64(runeLen(str(a, 0)))), nil
	}
	m["文字列分解"] = func(_ Context, a []value.Value) (value.Value, error) {
		runes := []rune(str(a, 0))
		items := make([]value.Value, len(runes))
		for i, r := range runes {
			items[i] = value.String(string(r))
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}
	m["文字列連結"] = func(_ Context, a []value.Value) (value.Value, error) {
		// 本家は a.join('') で連結するので、JavaScript の join 規則に従い
		// null と undefined は空文字として扱う (#221)
		return value.String(value.JoinString(a, "")), nil
	}
	m["連結"] = m["文字列連結"]
	m["追加"] = func(_ Context, a []value.Value) (value.Value, error) {
		if arr, ok := arg(a, 0).Array(); ok {
			arr.Set(arr.Len(), arg(a, 1))
			return arg(a, 0), nil
		}
		return value.String(str(a, 0) + str(a, 1)), nil
	}
	m["一行追加"] = func(ctx Context, a []value.Value) (value.Value, error) {
		if _, ok := arg(a, 0).Array(); ok {
			return m["追加"](ctx, a)
		}
		return value.String(str(a, 0) + str(a, 1) + "\n"), nil
	}

	// --- 位置を数える命令。位置は1から数える。 ---

	m["何文字目"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.Number(float64(indexOfRunes(str(a, 0), str(a, 1), 0))), nil
	}
	m["文字検索"] = func(_ Context, a []value.Value) (value.Value, error) {
		from := int(value.ToNumber(arg(a, 1)))
		if from <= 0 {
			from = 1
		}
		return value.Number(float64(indexOfRunes(str(a, 0), str(a, 2), from-1))), nil
	}

	// --- 部分文字列 ---

	m["文字抜出"] = func(_ Context, a []value.Value) (value.Value, error) {
		s := validUTF8(str(a, 0))
		start := int(value.ToNumber(arg(a, 1)))
		count := int(value.ToNumber(arg(a, 2)))
		if count <= 0 {
			return value.String(""), nil
		}
		// 負の開始位置は末尾から数える
		if start < 0 {
			start = runeLen(s) + start + 1
			if start < 0 {
				start = 1
			}
		}
		return value.String(sliceByRune(s, start-1, start+count-1)), nil
	}
	m["文字抜き出"] = m["文字抜出"] // @文字列SのA文字目からCNT文字を抽出する(Aが0未満の時は後ろからA文字目からCNT文字を抽出)(『文字抜出』の別名) // @もじぬきだし
	m["MID"] = m["文字抜出"]
	m["文字左部分"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(sliceByRune(validUTF8(str(a, 0)), 0, int(value.ToNumber(arg(a, 1))))), nil
	}
	m["LEFT"] = m["文字左部分"]
	m["文字右部分"] = func(_ Context, a []value.Value) (value.Value, error) {
		s := validUTF8(str(a, 0))
		start := runeLen(s) - int(value.ToNumber(arg(a, 1)))
		if start < 0 {
			start = 0
		}
		return value.String(sliceByRune(s, start, runeLen(s))), nil
	}
	m["RIGHT"] = m["文字右部分"]
	m["文字挿入"] = func(_ Context, a []value.Value) (value.Value, error) {
		s := validUTF8(str(a, 0))
		at := int(value.ToNumber(arg(a, 1)))
		if at <= 0 {
			at = 1
		}
		// 範囲外は末尾に挿入する (byteOffsetOfRune が末尾へ丸める)
		off := byteOffsetOfRune(s, at-1)
		return value.String(s[:off] + str(a, 2) + s[off:]), nil
	}
	m["文字削除"] = func(_ Context, a []value.Value) (value.Value, error) {
		s := validUTF8(str(a, 0))
		start := int(value.ToNumber(arg(a, 1))) - 1
		count := int(value.ToNumber(arg(a, 2)))
		if start < 0 {
			// 負の開始位置は末尾から数える (Array.prototype.splice と同じ)
			start = runeLen(s) + start
			if start < 0 {
				start = 0
			}
		}
		if count < 0 {
			count = 0
		}
		from := byteOffsetOfRune(s, start)
		to := from + byteOffsetOfRune(s[from:], count)
		return value.String(s[:from] + s[to:]), nil
	}

	// --- 検索と置換 ---

	m["文字始"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.Bool(strings.HasPrefix(str(a, 0), str(a, 1))), nil
	}
	m["文字終"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.Bool(strings.HasSuffix(str(a, 0), str(a, 1))), nil
	}
	m["出現回数"] = func(_ Context, a []value.Value) (value.Value, error) {
		// strings.Count は重ならない一致を数えるため、split(a).length - 1 と等価で、
		// 個数だけのために断片の配列を作らずに済む。
		// 検索語が空文字列のときは0回とする
		// (strings.Count(s, "") は rune数+1 を返すため。TS版 #2482 に合わせる)。
		search := str(a, 1)
		if search == "" {
			return value.Number(0), nil
		}
		return value.Number(float64(strings.Count(str(a, 0), search))), nil
	}
	m["置換"] = func(_ Context, a []value.Value) (value.Value, error) {
		// split して join するので、区切り文字が空なら間に挟み込む形になる
		if str(a, 1) != "" {
			return value.String(strings.ReplaceAll(str(a, 0), str(a, 1), str(a, 2))), nil
		}
		return value.String(strings.Join(splitString(str(a, 0), str(a, 1)), str(a, 2))), nil
	}
	m["単置換"] = func(_ Context, a []value.Value) (value.Value, error) {
		// 本家は String(s).replace(a, b) なので、最初の1回だけの置換で
		// 置換文字列の $ パターンが展開される (#222)
		s, from, to := str(a, 0), str(a, 1), str(a, 2)
		at := strings.Index(s, from)
		if at < 0 {
			return value.String(s), nil
		}
		repl := expandDollarPattern(to, from, s[:at], s[at+len(from):])
		return value.String(s[:at] + repl + s[at+len(from):]), nil
	}
	m["区切"] = func(_ Context, a []value.Value) (value.Value, error) {
		parts := splitString(str(a, 0), str(a, 1))
		items := make([]value.Value, len(parts))
		for i, p := range parts {
			items[i] = value.String(p)
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}
	m["文字列分割"] = func(_ Context, a []value.Value) (value.Value, error) {
		s, sep := str(a, 0), str(a, 1)
		before, after, found := strings.Cut(s, sep)
		items := []value.Value{value.String(s)}
		if found {
			items = []value.Value{value.String(before), value.String(after)}
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}
	m["切取"] = func(ctx Context, a []value.Value) (value.Value, error) {
		s, marker := str(a, 0), str(a, 1)
		before, after, found := strings.Cut(s, marker)
		if !found {
			ctx.SetSysVar("対象", value.String(""))
			return value.String(s), nil
		}
		ctx.SetSysVar("対象", value.String(after))
		return value.String(before), nil
	}
	m["範囲切取"] = func(ctx Context, a []value.Value) (value.Value, error) {
		s, start, end := str(a, 0), str(a, 1), str(a, 2)
		before, rest, found := strings.Cut(s, start)
		if !found {
			ctx.SetSysVar("対象", value.String(s))
			return value.String(""), nil
		}
		inside, after, found := strings.Cut(rest, end)
		if !found {
			ctx.SetSysVar("対象", value.String(before))
			return value.String(rest), nil
		}
		ctx.SetSysVar("対象", value.String(before+after))
		return value.String(inside), nil
	}
	m["出現"] = func(_ Context, a []value.Value) (value.Value, error) {
		container, wanted := arg(a, 0), arg(a, 1)
		if arr, ok := container.Array(); ok {
			for i := 0; i < arr.Len(); i++ {
				if value.StrictEquals(arr.Get(i), wanted) {
					return value.Bool(true), nil
				}
			}
			return value.Bool(false), nil
		}
		return value.Bool(strings.Contains(value.ToString(container), value.ToString(wanted))), nil
	}
	m["リフレイン"] = func(_ Context, a []value.Value) (value.Value, error) {
		// 負数はエラー。NaN は normalizeBoundedCount 側で弾かれる (#2481)
		if raw := value.ToNumber(arg(a, 1)); raw < 0 {
			return value.Undefined(), errors.New("『リフレイン』の回数には0以上の整数を指定してください。")
		}
		n, err := normalizeBoundedCount(arg(a, 1), "リフレイン", "回数")
		if err != nil {
			return value.Undefined(), err
		}
		s := value.ToString(arg(a, 0))
		if n > 0 && int64(len(s)) > int64(maxRepeatResult)/int64(n) {
			return value.Undefined(), errors.New("『リフレイン』の結果が大きすぎます。")
		}
		return value.String(strings.Repeat(s, n)), nil
	}

	// --- 空白の削除 ---

	m["トリム"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(strings.TrimFunc(str(a, 0), isSpace)), nil
	}
	m["空白除去"] = m["トリム"]
	m["左トリム"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(strings.TrimLeftFunc(str(a, 0), isSpace)), nil
	}
	m["右トリム"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(strings.TrimRightFunc(str(a, 0), isSpace)), nil
	}
	m["末尾空白除去"] = m["右トリム"]
	m["かなか判定"] = firstRuneBetween(0x3041, 0x309f)
	m["カタカナ判定"] = firstRuneBetween(0x30a1, 0x30fa)
	m["数字判定"] = func(_ Context, a []value.Value) (value.Value, error) {
		r, _ := firstRune(str(a, 0))
		return value.Bool((r >= '0' && r <= '9') || (r >= '０' && r <= '９')), nil
	}
	m["通貨形式"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(formatCurrency(str(a, 0))), nil
	}

	// --- 文字種の変換 ---

	m["大文字変換"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(strings.ToUpper(str(a, 0))), nil
	}
	m["小文字変換"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(strings.ToLower(str(a, 0))), nil
	}
	m["平仮名変換"] = shiftRunes(0x30A1, 0x30F6, -0x60)  // カタカナ → ひらがな
	m["カタカナ変換"] = shiftRunes(0x3041, 0x3096, +0x60) // ひらがな → カタカナ
	m["英数全角変換"] = mapRunes(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r + 0xFEE0
		}
		return r
	})
	m["英数半角変換"] = mapRunes(func(r rune) rune {
		if (r >= 'Ａ' && r <= 'Ｚ') || (r >= 'ａ' && r <= 'ｚ') || (r >= '０' && r <= '９') {
			return r - 0xFEE0
		}
		return r
	})
	m["英数記号全角変換"] = mapRunes(func(r rune) rune {
		if r == ' ' {
			return '　'
		}
		if r >= 0x21 && r <= 0x7e {
			return r + 0xfee0
		}
		return r
	})
	m["英数記号半角変換"] = mapRunes(func(r rune) rune {
		if r == '　' {
			return ' '
		}
		if r >= 0xff01 && r <= 0xff5e {
			return r - 0xfee0
		}
		return r
	})
	m["カタカナ全角変換"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(katakanaToFullWidth(str(a, 0))), nil
	}
	m["カタカナ半角変換"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(katakanaToHalfWidth(str(a, 0))), nil
	}
	m["全角変換"] = func(ctx Context, a []value.Value) (value.Value, error) {
		kana, _ := m["カタカナ全角変換"](ctx, a)
		return m["英数記号全角変換"](ctx, []value.Value{kana})
	}
	m["半角変換"] = func(ctx Context, a []value.Value) (value.Value, error) {
		kana, _ := m["カタカナ半角変換"](ctx, a)
		return m["英数記号半角変換"](ctx, []value.Value{kana})
	}

	// --- 桁揃え ---

	m["ゼロ埋"] = padLeft('0', "ゼロ埋")
	m["空白埋"] = padLeft(' ', "空白埋")

	// --- 文字コード ---

	m["ASC"] = func(_ Context, a []value.Value) (value.Value, error) {
		if arr, ok := arg(a, 0).Array(); ok {
			items := make([]value.Value, arr.Len())
			for i := range items {
				s := value.ToString(arr.Get(i))
				r, _ := utf8.DecodeRuneInString(s)
				if s == "" {
					r = 0
				}
				items[i] = value.Number(float64(r))
			}
			return value.ArrayValue(value.NewArray(items...)), nil
		}
		s := str(a, 0)
		if s == "" {
			return value.Number(0), nil
		}
		r, _ := utf8.DecodeRuneInString(s)
		return value.Number(float64(r)), nil
	}
	m["CHR"] = func(_ Context, a []value.Value) (value.Value, error) {
		if arr, ok := arg(a, 0).Array(); ok {
			items := make([]value.Value, arr.Len())
			for i := range items {
				items[i] = value.String(string(rune(int32(value.ToNumber(arr.Get(i))))))
			}
			return value.ArrayValue(value.NewArray(items...)), nil
		}
		return value.String(string(rune(int32(value.ToNumber(arg(a, 0)))))), nil
	}
}

// formatCurrency は『通貨形式』の整形を行う。整数部をバイト単位で
// 3桁ごとに区切り、小数部（最初の '.' 以降）は加工せずそのまま末尾へ付ける。
// 従来は区切りを挿入するたびに文字列全体をコピーしていたため、長い入力で
// 二乗オーダーになっていた (#361)。ここでは必要な出力長を先に求めて
// strings.Builder に予約し、一回の走査で生成する。グループ化は従来どおり
// バイト単位であり、全角数字が3バイトごとに区切られる挙動も変わらない。
func formatCurrency(s string) string {
	intEnd := strings.IndexByte(s, '.')
	if intEnd < 0 {
		intEnd = len(s)
	}

	signEnd := 0
	// intEnd > 0 のガードで、空文字列や '.' 始まりのときに s[0] を読まない。
	if intEnd > 0 && (s[0] == '-' || s[0] == '+') {
		signEnd = 1
	}

	digitsLen := intEnd - signEnd
	// digitsLen == 0 のとき (0-1)/3 は Go の整数除算で 0 に切り捨てられる
	// ため、カンマなしとして下でそのまま返る。
	commaCount := (digitsLen - 1) / 3
	if commaCount <= 0 {
		return s
	}

	var b strings.Builder
	b.Grow(len(s) + commaCount)

	// 先頭の符号は区切り対象にしない。
	b.WriteString(s[:signEnd])

	// 最初のグループだけ 1〜3 バイトで、残りは 3 バイトずつになる。
	// digitsLen - firstGroupLen は 3 の倍数なので、最後のグループも
	// ちょうど intEnd で終わる。
	firstGroupLen := digitsLen % 3
	if firstGroupLen == 0 {
		firstGroupLen = 3
	}
	b.WriteString(s[signEnd : signEnd+firstGroupLen])
	for i := signEnd + firstGroupLen; i < intEnd; i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}

	// 最初の '.' 以降は、2個目以降の '.' を含めて無加工で保持する。
	b.WriteString(s[intEnd:])
	return b.String()
}

const (
	fullWidthKana       = "アイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワヲンァィゥェォャュョッ、。ー「」"
	halfWidthKana       = "ｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄﾅﾆﾇﾈﾉﾊﾋﾌﾍﾎﾏﾐﾑﾒﾓﾔﾕﾖﾗﾘﾙﾚﾛﾜｦﾝｧｨｩｪｫｬｭｮｯ､｡ｰ｢｣ﾞﾟ"
	fullWidthVoicedKana = "ガギグゲゴザジズゼゾダヂヅデドバビブベボパピプペポヴ"
	halfWidthVoicedKana = "ｶﾞｷﾞｸﾞｹﾞｺﾞｻﾞｼﾞｽﾞｾﾞｿﾞﾀﾞﾁﾞﾂﾞﾃﾞﾄﾞﾊﾞﾋﾞﾌﾞﾍﾞﾎﾞﾊﾟﾋﾟﾌﾟﾍﾟﾎﾟｳﾞ"
)

// 変換表は初期化時に1度だけ作る (呼び出しごとの []rune 変換を避ける)
var (
	kanaFull, kanaHalf             = []rune(fullWidthKana), []rune(halfWidthKana)
	kanaVoicedFull, kanaVoicedHalf = []rune(fullWidthVoicedKana), []rune(halfWidthVoicedKana)
)

func katakanaToFullWidth(s string) string {
	full, half := kanaFull, kanaHalf
	voicedFull, voicedHalf := kanaVoicedFull, kanaVoicedHalf
	var b strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if i+1 < len(runes) {
			for j := 0; j+1 < len(voicedHalf); j += 2 {
				if runes[i] == voicedHalf[j] && runes[i+1] == voicedHalf[j+1] {
					b.WriteRune(voicedFull[j/2])
					i++
					goto converted
				}
			}
		}
		// 対応する全角文字がない単独の濁点・半濁点などは、そのまま残す。
		if j := runeIndex(half, runes[i]); j >= 0 && j < len(full) {
			b.WriteRune(full[j])
			goto converted
		}
		b.WriteRune(runes[i])
	converted:
	}
	return b.String()
}

func katakanaToHalfWidth(s string) string {
	full, half := kanaFull, kanaHalf
	voicedFull, voicedHalf := kanaVoicedFull, kanaVoicedHalf
	var b strings.Builder
	for _, r := range s {
		if i := runeIndex(voicedFull, r); i >= 0 {
			b.WriteRune(voicedHalf[i*2])
			b.WriteRune(voicedHalf[i*2+1])
			continue
		}
		if i := runeIndex(full, r); i >= 0 {
			b.WriteRune(half[i])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func runeIndex(items []rune, wanted rune) int {
	for i, r := range items {
		if r == wanted {
			return i
		}
	}
	return -1
}

func firstRune(s string) (rune, bool) {
	for _, r := range s {
		return r, true
	}
	return 0, false
}

func firstRuneBetween(low, high rune) Impl {
	return func(_ Context, a []value.Value) (value.Value, error) {
		r, ok := firstRune(str(a, 0))
		return value.Bool(ok && r >= low && r <= high), nil
	}
}

// padLeft builds 『ゼロ埋』 and 『空白埋』, which pad on the left to a width
// counted in runes and never truncate.
func padLeft(fill rune, cmd string) Impl {
	return func(_ Context, a []value.Value) (value.Value, error) {
		// 無限大や極端に大きな桁数は、埋め始める前に止める (#2480)
		width, err := normalizeBoundedCount(arg(a, 1), cmd, "桁数")
		if err != nil {
			return value.Undefined(), err
		}
		s := value.ToString(arg(a, 0))
		n := runeLen(s)
		if width <= n {
			return value.String(s), nil
		}
		return value.String(strings.Repeat(string(fill), width-n) + s), nil
	}
}

// maxCount は『ゼロ埋』『空白埋』の桁数と『リフレイン』の回数の上限。
// 本家 TypeScript 版 plugin_system_string.mts の MAX_COUNT と同じ値。
// 非有限値や極端に大きな値で処理が終わらなくなるのを防ぐ (#2480, #2481)。
const maxCount = 1000000

// maxRepeatResult は『リフレイン』が作る結果の長さの上限（バイト単位）。
// 本家は V8 の最大文字列長を超えると RangeError になるので、Go版も
// 確保してしまう前に同じ文面のエラーで止める (#2481)。
const maxRepeatResult = 1 << 29

// normalizeBoundedCount は桁数・回数を有限の整数（端数は切り捨て）に整える。
// 本家 normalizeBoundedCount と同じ順序で検査する。負数は許容し、
// 許可しない命令側で先に弾く。
func normalizeBoundedCount(v value.Value, cmd, unit string) (int, error) {
	n := value.ToNumber(v)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("『%s』の%sには有限の整数を指定してください。", cmd, unit)
	}
	n = math.Trunc(n)
	if n > maxCount {
		return 0, fmt.Errorf("『%s』の%sが大きすぎます。", cmd, unit)
	}
	// 巨大な負数は int に収まらない。-maxCount 以下は桁数・回数ともに
	// 「足りないので何もしない」場合なので、結果が変わらない範囲で丸める。
	if n < -maxCount {
		n = -maxCount
	}
	return int(n), nil
}

// shiftRunes builds a command that moves the runes in a range by delta, which
// is how kana conversion works.
func shiftRunes(from, to, delta rune) Impl {
	return mapRunes(func(r rune) rune {
		if r >= from && r <= to {
			return r + delta
		}
		return r
	})
}

func mapRunes(f func(rune) rune) Impl {
	return func(_ Context, a []value.Value) (value.Value, error) {
		return value.String(strings.Map(f, value.ToString(arg(a, 0)))), nil
	}
}

// indexOfRunes reports the 1-based rune position of sub in s, searching from
// the rune offset from. It reports 0 when sub does not occur.
func indexOfRunes(s, sub string, from int) int {
	s = validUTF8(s)
	if from < 0 {
		from = 0
	}
	off := byteOffsetOfRune(s, from)
	if from > 0 && off == len(s) && runeLen(s) < from {
		return 0
	}
	rest := s[off:]
	at := strings.Index(rest, sub)
	if at < 0 {
		return 0
	}
	return from + runeLen(rest[:at]) + 1
}

// validUTF8 は不正なバイトを U+FFFD に置き換えた文字列を返す。従来の
// []rune 変換と同じ結果になり、有効な UTF-8 ならコピーせずそのまま返す。
func validUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return string([]rune(s))
}

// byteOffsetOfRune は s の n 番目(0始まり)のルーンの先頭バイト位置を返す。
// n が範囲外なら len(s) に丸める。全体を []rune へ変換せずに済む。
func byteOffsetOfRune(s string, n int) int {
	if n <= 0 {
		return 0
	}
	i := 0
	for ; n > 0 && i < len(s); n-- {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return i
}

// sliceByRune は sliceRunes(runes, i, j) 相当を文字列のまま行う。
func sliceByRune(s string, i, j int) string {
	if i < 0 {
		i = 0
	}
	if i >= j {
		return ""
	}
	from := byteOffsetOfRune(s, i)
	return s[from : from+byteOffsetOfRune(s[from:], j-i)]
}

// sliceRunes takes runes[i:j], clamping both ends.
func sliceRunes(runes []rune, i, j int) []rune {
	if i < 0 {
		i = 0
	}
	if j > len(runes) {
		j = len(runes)
	}
	if i >= j {
		return nil
	}
	return runes[i:j]
}

// spliceRunes removes count runes starting at start, as Array.prototype.splice
// does: a negative start counts from the end, and the range is clamped.
func spliceRunes(runes []rune, start, count int) []rune {
	if start < 0 {
		start = len(runes) + start
		if start < 0 {
			start = 0
		}
	}
	if start > len(runes) {
		start = len(runes)
	}
	if count < 0 {
		count = 0
	}
	end := start + count
	if end > len(runes) {
		end = len(runes)
	}
	out := make([]rune, 0, len(runes)-(end-start))
	out = append(out, runes[:start]...)
	return append(out, runes[end:]...)
}

// expandDollarPattern は JavaScript の String.prototype.replace が置換
// 文字列に行う $ パターン展開（GetSubstitution）を再現する。
// 文字列検索による1回置換にはキャプチャがないため、$$（$そのもの）、
// $&（一致した部分文字列）、$`（一致位置より前）、$'（一致位置より後）
// だけが展開され、$n・$nn・$<name>・末尾の孤立した $ はそのまま残る。
func expandDollarPattern(repl, matched, before, after string) string {
	var b strings.Builder
	for i := 0; i < len(repl); i++ {
		if repl[i] != '$' || i+1 >= len(repl) {
			b.WriteByte(repl[i])
			continue
		}
		switch repl[i+1] {
		case '$':
			b.WriteByte('$')
		case '&':
			b.WriteString(matched)
		case '`':
			b.WriteString(before)
		case '\'':
			b.WriteString(after)
		default:
			b.WriteByte('$')
			continue
		}
		i++
	}
	return b.String()
}

// splitString splits s by sep. An empty separator splits into single
// characters, as JavaScript's String.prototype.split does — by code point
// here, rather than by UTF-16 code unit.
func splitString(s, sep string) []string {
	if sep == "" {
		runes := []rune(s)
		out := make([]string, len(runes))
		for i, r := range runes {
			out[i] = string(r)
		}
		return out
	}
	return strings.Split(s, sep)
}

// isSpace matches what JavaScript's \s does, which is what トリム removes.
func isSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0x00A0, 0xFEFF, 0x2028, 0x2029:
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// str reads an argument as a string.
func str(args []value.Value, i int) string { return value.ToString(arg(args, i)) }
