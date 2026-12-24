// Package nodelib holds the commands that reach outside the program: files,
// the operating system, and the process itself (plugin_node's territory).
//
// Unlike internal/stdlib, nothing here is covered by the compatibility
// guarantee (AGENTS.md §3). The command names follow the TypeScript version so
// that existing scripts read the same, but the behaviour is free to be the Go
// one where that is clearer.
package nodelib

import (
	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
)

// Plugin is the nodelib command set, ready to merge into a registry.
type Plugin struct{}

// New creates the plugin.
func New() *Plugin { return &Plugin{} }

// FuncList gives the signatures the lexer and parser need.
func (p *Plugin) FuncList() lexer.FuncList {
	list := lexer.FuncList{}
	list["ダイアログキャンセル値"] = &lexer.FuncItem{ // @尋ねる系ダイアログをキャンセルしたときに返す値 // @だいあろぐきゃんせるち
		Name: "ダイアログキャンセル値", Type: "var", Value: "",
	}
	// nodelib の命令はすべて Pure=true として登録する。
	stdlib.AddCommands(list, commands(), true)
	for name, v := range constants() {
		list[name] = &lexer.FuncItem{Name: name, Type: "const", Value: v}
	}
	return list
}

// Impls gives the implementations.
func (p *Plugin) Impls() map[string]stdlib.Impl {
	return stdlib.CommandImpls(commands())
}
