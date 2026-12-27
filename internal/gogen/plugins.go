package gogen

import (
	"fmt"
	"sort"

	"github.com/kujirahand/nadesiko3go/internal/csvlib"
	"github.com/kujirahand/nadesiko3go/internal/imagelib"
	"github.com/kujirahand/nadesiko3go/internal/inilib"
	"github.com/kujirahand/nadesiko3go/internal/maillib"
	"github.com/kujirahand/nadesiko3go/internal/mathlib"
	"github.com/kujirahand/nadesiko3go/internal/nodelib"
	"github.com/kujirahand/nadesiko3go/internal/officelib"
	"github.com/kujirahand/nadesiko3go/internal/pdflib"
	"github.com/kujirahand/nadesiko3go/internal/sqlitelib"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/tomllib"
)

// pluginSpec は pluginConstructors の1項目。
type pluginSpec struct {
	plugin func() stdlib.Plugin
	rtCall string
	// importPath / importAlias は、生成コードが pkg/runtime のほかに
	// import するパッケージ。通常のプラグインは空文字。
	importPath  string
	importAlias string
}

// pluginRT names the pkg/runtime constructor that stands in for one plugin,
// so that Generate can build a registry in generated code identical to the
// one BuildRegistry gives the caller for compiling — the two must never
// disagree, because a stdlib command's ID depends on the full, sorted set of
// commands the registry was built with (AGENTS.md §12: a mismatch here calls
// the wrong command silently instead of failing loudly).
var pluginConstructors = map[string]pluginSpec{
	"nodelib":   {func() stdlib.Plugin { return nodelib.New() }, "rt.NodeLib()", "", ""},
	"csvlib":    {func() stdlib.Plugin { return csvlib.New() }, "rt.CSVLib()", "", ""},
	"mathlib":   {func() stdlib.Plugin { return mathlib.New() }, "rt.MathLib()", "", ""},
	"sqlitelib": {func() stdlib.Plugin { return sqlitelib.New() }, "rt.SQLiteLib()", "", ""},
	"officelib": {func() stdlib.Plugin { return officelib.New() }, "rt.OfficeLib()", "", ""},
	"pdflib":    {func() stdlib.Plugin { return pdflib.New() }, "rt.PDFLib()", "", ""},
	"imagelib":  {func() stdlib.Plugin { return imagelib.New() }, "rt.ImageLib()", "", ""},
	"tomllib":   {func() stdlib.Plugin { return tomllib.New() }, "rt.TOMLLib()", "", ""},
	"inilib":    {func() stdlib.Plugin { return inilib.New() }, "rt.INILib()", "", ""},
	"maillib":   {func() stdlib.Plugin { return maillib.New() }, "rt.MailLib()", "", ""},
}

// ExternalPlugin は、ホスト側バイナリだけがリンクするプラグインを
// Generate / BuildRegistry へ登録するための情報。
type ExternalPlugin struct {
	Plugin      func() stdlib.Plugin // コンパイル側レジストリ用
	Call        string               // 生成コード側のコンストラクタ呼び出し (例 "rtgui.GUILib()")
	ImportPath  string               // 生成コードが import するパス
	ImportAlias string               // 生成コード側の import エイリアス
}

// RegisterExternalPlugin は外部プラグインを登録する。同名が既にある場合や
// 必須項目が欠ける場合はエラーを返す。gogen 自身は cgo 依存プラグイン
// (guilib) を import しないための仕組みで、gonako-gui のようなホストが
// 自分が既にリンクしているプラグインだけを有効化する。
func RegisterExternalPlugin(name string, p ExternalPlugin) error {
	if name == "" || p.Plugin == nil || p.Call == "" || p.ImportPath == "" || p.ImportAlias == "" {
		return fmt.Errorf("外部プラグイン %q の登録情報が足りません", name)
	}
	if _, ok := pluginConstructors[name]; ok {
		return fmt.Errorf("プラグイン %q は既に登録されています", name)
	}
	pluginConstructors[name] = pluginSpec{p.Plugin, p.Call, p.ImportPath, p.ImportAlias}
	return nil
}

// pluginImportsFor は選択されたプラグイン名から、生成コードへ追加する
// import の一覧 ({alias, path}) を重複なく返す。
func pluginImportsFor(names []string) ([][2]string, error) {
	var imports [][2]string
	seen := map[string]bool{}
	for _, name := range names {
		c, ok := pluginConstructors[name]
		if !ok {
			return nil, fmt.Errorf("知らないプラグインです: %s（使えるのは %v）", name, PluginNames())
		}
		if c.importPath == "" || seen[c.importPath] {
			continue
		}
		seen[c.importPath] = true
		imports = append(imports, [2]string{c.importAlias, c.importPath})
	}
	return imports, nil
}

// DefaultPlugins は gengo が既定でリンクする非GUIプラグインの一覧を返す。
// コンパイル側と生成コード側のレジストリを揃えるため、従来の順序を保つ。
// 呼び出し元が変更できるよう、毎回新しいスライスを返す。
func DefaultPlugins() []string {
	return []string{"nodelib", "csvlib", "mathlib", "tomllib", "inilib", "sqlitelib", "officelib", "pdflib", "imagelib", "maillib"}
}

// PluginNames lists the plugins BuildRegistry and Generate know, sorted.
func PluginNames() []string {
	names := make([]string, 0, len(pluginConstructors))
	for name := range pluginConstructors {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// BuildRegistry builds the registry a caller should compile source with in
// order to match a Generate call given the same names.
func BuildRegistry(names []string) (*stdlib.Registry, error) {
	plugins := make([]stdlib.Plugin, 0, len(names))
	for _, name := range names {
		c, ok := pluginConstructors[name]
		if !ok {
			return nil, fmt.Errorf("知らないプラグインです: %s（使えるのは %v）", name, PluginNames())
		}
		plugins = append(plugins, c.plugin())
	}
	return stdlib.NewRegistry(plugins...), nil
}

// registryCallFor turns Options.Plugins into the rt.NewRegistry(...) call
// generated code builds its Machine's registry with.
func registryCallFor(names []string) (string, error) {
	args := make([]string, 0, len(names))
	for _, name := range names {
		c, ok := pluginConstructors[name]
		if !ok {
			return "", fmt.Errorf("知らないプラグインです: %s（使えるのは %v）", name, PluginNames())
		}
		args = append(args, c.rtCall)
	}
	call := "rt.NewRegistry("
	for i, a := range args {
		if i > 0 {
			call += ", "
		}
		call += a
	}
	call += ")"
	return call, nil
}
