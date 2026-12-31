package stdlib

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/lexer/josi"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// implementations returns the commands that are implemented so far. A command
// in the signature table without an entry here parses and compiles, but raises
// 未実装 when it actually runs.
func implementations() map[string]Impl {
	m := map[string]Impl{}

	// --- 表示と出力 ---
	m["表示"] = func(ctx Context, args []value.Value) (value.Value, error) {
		ctx.Print(value.ToString(Arg(args, 0)))
		return value.Undefined(), nil
	}
	m["継続表示"] = func(ctx Context, args []value.Value) (value.Value, error) {
		ctx.Write(value.ToString(Arg(args, 0)))
		return value.Undefined(), nil
	}
	m["連続表示"] = func(ctx Context, args []value.Value) (value.Value, error) {
		// 本家は a.join('') してから表示するので、join 規則で
		// null/undefined は空文字になる (#221)
		ctx.Print(value.JoinString(args, ""))
		return value.Undefined(), nil
	}
	m["連続無改行表示"] = func(ctx Context, args []value.Value) (value.Value, error) {
		ctx.Write(value.JoinString(args, ""))
		return value.Undefined(), nil
	}
	m["ハテナ関数実行"] = m["表示"] // 『??』のエイリアス #1745
	m["言"] = func(ctx Context, args []value.Value) (value.Value, error) {
		message := value.ToString(Arg(args, 0))
		if dialogs, ok := ctx.(DialogContext); ok {
			_, _, supported, err := dialogs.ShowDialog("alert", message)
			if err != nil {
				return value.Undefined(), err
			}
			if supported {
				return value.Undefined(), nil
			}
		}
		// ダイアログ非対応では stdout への書き出しだけにし、表示ログには
		// 残さない。本家の sys.logger.send('stdout', ...) 相当 (#224)
		if w, ok := ctx.(LineWriterContext); ok {
			w.WriteLine(message)
		} else {
			ctx.Write(message + "\n")
		}
		return value.Undefined(), nil
	}
	m["コンソール表示"] = m["表示"]

	// --- 動的実行とデバッグ ---
	evalCommand := func(name string, keepEnv bool) Impl {
		return func(ctx Context, args []value.Value) (value.Value, error) {
			ec, ok := ctx.(EvalContext)
			if !ok {
				return value.Undefined(), errors.New("この実行環境では『" + name + "』は使えません。")
			}
			out, err := ec.RunDynamic(value.ToString(Arg(args, 0)), keepEnv)
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(out), nil
		}
	}
	m["ナデシコ"] = evalCommand("ナデシコ", false)
	m["ナデシコ続"] = evalCommand("ナデシコ続", true)
	m["__DEBUG"] = func(ctx Context, _ []value.Value) (value.Value, error) {
		// 本家は sys 全体を console.log に出すが、Go版では出さない
		ctx.SetCommandState("__DEBUG", value.Bool(true))
		return value.Undefined(), nil
	}
	m["__DEBUG_BP_WAIT"] = func(ctx Context, args []value.Value) (value.Value, error) {
		line := Arg(args, 0)
		lineNum := value.ToNumber(line)
		hit := false
		if value.ToBool(ctx.SysVar("__DEBUG強制待機")) {
			ctx.SetSysVar("__DEBUG強制待機", value.Number(0))
			hit = true
		}
		if a, ok := ctx.SysVar("__DEBUGブレイクポイント一覧").Array(); ok {
			for i := 0; i < a.Len(); i++ {
				if value.ToNumber(a.Get(i)) == lineNum {
					hit = true
					break
				}
			}
		}
		if !hit {
			return line, nil
		}
		if value.ToString(ctx.SysVar("プラグイン名")) != "メイン" {
			return line, nil
		}
		// エディタ連携がない環境で無限に止まらないよう、最大10秒相当で打ち切る
		for i := 0; i < 100; i++ {
			flag := ctx.SysVar("__DEBUG待機フラグ")
			if flag.Kind() == value.KindNumber && value.ToNumber(flag) == 1 {
				ctx.SetSysVar("__DEBUG待機フラグ", value.Number(0))
				return line, nil
			}
			if err := ctx.Wait(0.1); err != nil {
				return value.Undefined(), err
			}
		}
		return line, nil
	}
	m["表示ログクリア"] = func(ctx Context, _ []value.Value) (value.Value, error) {
		ctx.SetSysVar("表示ログ", value.String(""))
		return value.Undefined(), nil
	}

	// --- 演算 ---
	m["足"] = binaryNumber(func(a, b value.Value) float64 {
		return value.Add(value.ParseFloat(a), value.ParseFloat(b))
	})
	m["掛"] = binaryNumber(value.Mul)
	m["AND"] = binaryNumber(value.BitAnd)
	m["OR"] = binaryNumber(value.BitOr)
	m["XOR"] = binaryNumber(value.BitXor)

	// --- 範囲オブジェクト (#1704) ---
	m["範囲"] = func(_ Context, args []value.Value) (value.Value, error) {
		d := value.NewDict()
		d.Set("先頭", Arg(args, 0))
		d.Set("末尾", Arg(args, 1))
		return value.DictValue(d), nil
	}
	m["空配列"] = func(_ Context, _ []value.Value) (value.Value, error) {
		return value.ArrayValue(value.NewArray()), nil
	}
	m["空辞書"] = func(_ Context, _ []value.Value) (value.Value, error) {
		return value.DictValue(value.NewDict()), nil
	}
	m["空ハッシュ"] = m["空辞書"]
	m["空オブジェクト"] = m["空辞書"]

	// --- 型変換と判定 ---
	m["整数変換"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.Number(value.ParseInt(Arg(args, 0))), nil
	}
	m["実数変換"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.Number(value.ParseFloat(Arg(args, 0))), nil
	}
	m["文字列変換"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.String(value.ToString(Arg(args, 0))), nil
	}
	m["変数型確認"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.String(value.TypeName(Arg(args, 0))), nil
	}
	m["真偽判定"] = func(_ Context, args []value.Value) (value.Value, error) {
		// 真偽値ではなく『真』『偽』という文字列を返す
		if value.ToBool(Arg(args, 0)) {
			return value.String("真"), nil
		}
		return value.String("偽"), nil
	}
	m["数列判定"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.Bool(allDigitsRE.MatchString(value.ToString(Arg(args, 0)))), nil
	}
	m["非数判定"] = func(_ Context, args []value.Value) (value.Value, error) {
		// Number.isNaN 相当: 値そのものが数値型のNaNのときのみ真 (#223)
		n, isNumber := Arg(args, 0).Number()
		return value.Bool(isNumber && math.IsNaN(n)), nil
	}
	m["NAN判定"] = func(_ Context, args []value.Value) (value.Value, error) {
		// isNaN 相当: 数値へ変換してから判定する
		return value.Bool(math.IsNaN(value.ToNumber(Arg(args, 0)))), nil
	}
	m["HEX"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.String(strconv.FormatInt(int64(value.ToNumber(Arg(args, 0))), 16)), nil
	}
	m["進数変換"] = func(_ Context, args []value.Value) (value.Value, error) {
		base := int(value.ToNumber(Arg(args, 1)))
		if base < 2 || base > 36 {
			return value.String(""), nil
		}
		return value.String(strconv.FormatInt(int64(value.ToNumber(Arg(args, 0))), base)), nil
	}
	m["二進"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.String(strconv.FormatInt(int64(value.ToNumber(Arg(args, 0))), 2)), nil
	}
	m["二進表示"] = func(ctx Context, args []value.Value) (value.Value, error) {
		got, _ := m["二進"](ctx, args)
		ctx.Print(value.ToString(got))
		return value.Undefined(), nil
	}
	m["RGB"] = func(_ Context, args []value.Value) (value.Value, error) {
		component := func(v value.Value) string {
			s := "00" + strconv.FormatInt(int64(value.ParseInt(v)), 16)
			return s[len(s)-2:]
		}
		return value.String("#" + component(Arg(args, 0)) + component(Arg(args, 1)) + component(Arg(args, 2))), nil
	}

	for alias, canonical := range map[string]string{
		"TOSTR": "文字列変換", "TOINT": "整数変換", "INT": "整数変換",
		"TOFLOAT": "実数変換", "FLOAT": "実数変換", "TYPEOF": "変数型確認",
	} {
		m[alias] = m[canonical]
	}

	// --- エラー ---
	m["エラー発生"] = func(_ Context, args []value.Value) (value.Value, error) {
		return value.Undefined(), errors.New(value.ToString(Arg(args, 0)))
	}
	m["システム関数一覧取得"] = func(_ Context, _ []value.Value) (value.Value, error) {
		names := make([]string, 0)
		for name, item := range ParserFuncList() {
			if item.Type == "func" {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		return stringsToArray(names), nil
	}
	m["システム関数存在"] = func(_ Context, args []value.Value) (value.Value, error) {
		item, ok := ParserFuncList()[value.ToString(Arg(args, 0))]
		return value.Bool(ok && item.Type == "func"), nil
	}
	m["実行"] = func(ctx Context, args []value.Value) (value.Value, error) {
		item := Arg(args, 0)
		fn, ok := item.Func()
		if !ok && item.Kind() == value.KindString {
			fn = ctx.FindFunc(value.ToString(item))
			ok = fn != nil
		}
		if !ok {
			return item, nil
		}
		return ctx.CallFunc(fn, nil)
	}
	m["ASYNC"] = func(_ Context, _ []value.Value) (value.Value, error) {
		return value.Undefined(), nil
	}
	m["AWAIT実行"] = func(ctx Context, args []value.Value) (value.Value, error) {
		callable := Arg(args, 0)
		fn, ok := callable.Func()
		if !ok && callable.Kind() == value.KindString {
			fn = ctx.FindFunc(value.ToString(callable))
			ok = fn != nil
		}
		if !ok {
			return value.Undefined(), errors.New("『AWAIT実行』の第一引数はなでしこ関数名かFunction型で指定してください。")
		}
		callArgs := []value.Value{Arg(args, 1)}
		if array, ok := Arg(args, 1).Array(); ok {
			callArgs = array.Values()
		}
		return ctx.CallFunc(fn, callArgs)
	}
	m["JSオブジェクト取得"] = func(ctx Context, args []value.Value) (value.Value, error) {
		name := value.ToString(Arg(args, 0))
		if got := ctx.FindValue(name); got.Kind() != value.KindUndefined {
			return got, nil
		}
		if fn := ctx.FindFunc(name); fn != nil {
			return value.FuncValue(fn), nil
		}
		return value.Undefined(), nil
	}
	m["実行時間計測"] = func(ctx Context, args []value.Value) (value.Value, error) {
		item := Arg(args, 0)
		fn, ok := item.Func()
		if !ok && item.Kind() == value.KindString {
			fn = ctx.FindFunc(value.ToString(item))
			ok = fn != nil
		}
		if !ok {
			return value.Undefined(), errors.New("『実行時間計測』には関数を指定してください。")
		}
		start := time.Now()
		if _, err := ctx.CallFunc(fn, nil); err != nil {
			return value.Undefined(), err
		}
		return value.Number(float64(time.Since(start).Nanoseconds()) / 1e6), nil
	}
	m["デバッグ表示"] = func(ctx Context, args []value.Value) (value.Value, error) {
		v := Arg(args, 0)
		var s string
		if v.Kind() == value.KindArray || v.Kind() == value.KindDict {
			if jsonStr, err := encodeJSON(v); err == nil {
				s = jsonStr
			} else {
				s = value.ToString(v)
			}
		} else {
			s = value.ToString(v)
		}
		fname, line := ctx.CurrentSourcePos()
		var prefix string
		if fname != "" && line > 0 {
			prefix = fmt.Sprintf("%s(%d): ", fname, line)
		} else if line > 0 {
			prefix = fmt.Sprintf("(%d): ", line)
		}
		ctx.Print(prefix + s)
		return value.Undefined(), nil
	}
	m["ハテナ関数設定"] = func(ctx Context, args []value.Value) (value.Value, error) {
		ctx.SetCommandState("ハテナ関数", cloneValue(Arg(args, 0)))
		return value.Undefined(), nil
	}
	m["ハテナ関数実行"] = func(ctx Context, args []value.Value) (value.Value, error) {
		pipeline := ctx.CommandState("ハテナ関数")
		if pipeline.Kind() == value.KindUndefined {
			pipeline = value.String("表示")
		}
		current := Arg(args, 0)
		if names, ok := pipeline.Array(); ok {
			for i := 0; i < names.Len(); i++ {
				var err error
				current, err = ctx.CallCommand(value.ToString(names.Get(i)), []value.Value{current})
				if err != nil {
					return value.Undefined(), err
				}
			}
			return current, nil
		}
		return ctx.CallCommand(value.ToString(pipeline), []value.Value{current})
	}
	m["グローバル関数一覧取得"] = func(ctx Context, _ []value.Value) (value.Value, error) {
		return stringsToArray(ctx.GlobalFuncNames()), nil
	}
	m["プラグイン名設定"] = func(ctx Context, args []value.Value) (value.Value, error) {
		ctx.SetSysVar("プラグイン名", Arg(args, 0))
		return value.Undefined(), nil
	}
	m["名前空間設定"] = func(ctx Context, args []value.Value) (value.Value, error) {
		stack, _ := ctx.CommandState("名前空間スタック").Array()
		if stack == nil {
			stack = value.NewArray()
		}
		pair := value.NewArray(ctx.SysVar("名前空間"), ctx.SysVar("プラグイン名"))
		stack.Set(stack.Len(), value.ArrayValue(pair))
		ctx.SetCommandState("名前空間スタック", value.ArrayValue(stack))
		ctx.SetSysVar("名前空間", Arg(args, 0))
		return value.Undefined(), nil
	}
	m["名前空間ポップ"] = func(ctx Context, _ []value.Value) (value.Value, error) {
		stack, ok := ctx.CommandState("名前空間スタック").Array()
		if !ok || stack.Len() == 0 {
			return value.Undefined(), nil
		}
		pair, _ := stack.Get(stack.Len() - 1).Array()
		stack.Truncate(stack.Len() - 1)
		ctx.SetSysVar("名前空間", pair.Get(0))
		ctx.SetSysVar("プラグイン名", pair.Get(1))
		return value.Undefined(), nil
	}
	m["拝啓"] = func(ctx Context, _ []value.Value) (value.Value, error) {
		ctx.SetCommandState("礼節レベル", value.Number(0))
		return value.Undefined(), nil
	}
	for _, name := range []string{"お願", "ください", "です"} {
		m[name] = func(ctx Context, _ []value.Value) (value.Value, error) {
			level := reisetuLevel(ctx)
			ctx.SetCommandState("礼節レベル", value.Number(level+1))
			return value.Undefined(), nil
		}
	}
	m["敬具"] = func(ctx Context, _ []value.Value) (value.Value, error) {
		level := reisetuLevel(ctx)
		ctx.SetCommandState("礼節レベル", value.Number(level+100))
		return value.Undefined(), nil
	}
	m["礼節レベル取得"] = func(ctx Context, _ []value.Value) (value.Value, error) {
		return value.Number(reisetuLevel(ctx)), nil
	}
	m["プラグイン一覧取得"] = func(_ Context, _ []value.Value) (value.Value, error) {
		return stringsToArray([]string{"plugin_system"}), nil
	}
	m["モジュール一覧取得"] = m["プラグイン一覧取得"]
	m["予約語一覧取得"] = func(_ Context, _ []value.Value) (value.Value, error) {
		return stringsToArray(lexer.ReservedWords()), nil
	}
	m["助詞一覧取得"] = func(_ Context, _ []value.Value) (value.Value, error) {
		return stringsToArray(josi.List), nil
	}

	mathImpls(m)
	stringImpls(m)
	urlImpls(m)
	datetimeImpls(m)
	arrayImpls(m)
	dictImpls(m)
	regexpImpls(m)
	timerImpls(m)
	return m
}

// allDigitsRE は『数列判定』が数値とみなす文字列の正規表現である。
// 本家 TypeScript 版（core/src/plugin_system_string.mts の『数列判定』）の
// checkerRE と、文字クラス・量指定・分岐を1対1で合わせてある。
// 判定の歴史は次の2件（本家の修正に合わせてある）。
//   - #2483: 符号のみ（「+」「-」「＋」）や「.」単独を受理しないよう、数字を必須にした
//   - d2dac011: 小数部を省略した指数表記（「123.e1」「123.」）も受理する
// 空文字列は正規表現に一致しないので、本家の `s === ''` の分岐は持たない。
var allDigitsRE = regexp.MustCompile(`^[+\-＋－]?(?:[0-9０-９]+(?:[.．][0-9０-９]*)?|[.．][0-9０-９]+)(?:[eEｅＥ][+\-＋－]?[0-9０-９]+)?$`)

// binaryNumber adapts a two-operand numeric operation into a command.
func binaryNumber(f func(a, b value.Value) float64) Impl {
	return func(_ Context, args []value.Value) (value.Value, error) {
		return value.Number(f(Arg(args, 0), Arg(args, 1))), nil
	}
}

// Arg は i 番目の引数を返す。範囲外（不足している引数）は undefined として扱う。
// 外部プラグイン相当のパッケージからも共通で使う。
func Arg(args []value.Value, i int) value.Value {
	if i < 0 || i >= len(args) {
		return value.Undefined()
	}
	return args[i]
}

func stringsToArray(items []string) value.Value {
	values := make([]value.Value, len(items))
	for i, item := range items {
		values[i] = value.String(item)
	}
	return value.ArrayValue(value.NewArray(values...))
}

// reisetuLevel は CommandState の「礼節レベル」を読む。未設定 (Undefined) は
// 本家 TS 版 (plugin_system.mts の `if (!sys.__reisetu) { sys.__reisetu = 0 }`)
// に合わせて 0 と扱い、それ以外は value.ToNumber の値を返す。これがないと
// 敬語命令のレベルが一度も初期化されない限り NaN のままになる。
func reisetuLevel(ctx Context) float64 {
	v := ctx.CommandState("礼節レベル")
	if v.Kind() == value.KindUndefined {
		return 0
	}
	return value.ToNumber(v)
}
