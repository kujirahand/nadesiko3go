package stdlib

import "github.com/kujirahand/nadesiko3go/internal/lexer"

// Command はプラグインが命令を宣言するための共通型です。
// 各プラグインは命令名→Command の対応表を作り、AddCommands で
// FuncList へ、CommandImpls で実装の対応表へ変換します。
type Command struct {
	// Josi は引数ごとの助詞の候補です。
	Josi [][]string
	// ReturnNone は戻り値を持たない命令かどうかです。
	ReturnNone bool
	// Pure は副作用のない命令かどうかです。
	Pure bool
	// Variadic は可変長引数の命令かどうかです（FuncItem.IsVariableJosi）。
	Variadic bool
	// Optional は引数ごとの省略可否です（FuncItem.OptionalArgs）。
	Optional []bool
	// Compact は実値の引数を先頭から詰め直す対象かどうかです（FuncItem.CompactArgs）。
	Compact bool
	// Async は非同期命令かどうかです（FuncItem.AsyncFn）。
	Async bool
	// Fn は命令の実装です。
	Fn Impl
}

// AddCommands は commands の各命令を FuncItem に変換して list へ追加します。
// pure はプラグイン全体での Pure の既定値で、命令ごとの Pure と OR を取ります
// （nodelib は全命令が Pure=true、他は false を渡し命令ごとの指定に従います）。
func AddCommands(list lexer.FuncList, commands map[string]Command, pure bool) {
	for name, c := range commands {
		list[name] = &lexer.FuncItem{
			Name:           name,
			Type:           "func",
			Josi:           c.Josi,
			ReturnNone:     c.ReturnNone,
			Pure:           c.Pure || pure,
			IsVariableJosi: c.Variadic,
			AsyncFn:        c.Async,
			OptionalArgs:   c.Optional,
			CompactArgs:    c.Compact,
		}
	}
}

// CommandImpls は commands から命令名→実装の対応表を作ります。
func CommandImpls(commands map[string]Command) map[string]Impl {
	out := make(map[string]Impl, len(commands))
	for name, c := range commands {
		out[name] = c.Fn
	}
	return out
}
