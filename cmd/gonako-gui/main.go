package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"golang.design/x/clipboard"

	"github.com/kujirahand/nadesiko3go/cmd/gonako-gui/internal/runcwd"
	"github.com/kujirahand/nadesiko3go/internal/csvlib"
	"github.com/kujirahand/nadesiko3go/internal/deskutil"
	"github.com/kujirahand/nadesiko3go/internal/editorlint"
	"github.com/kujirahand/nadesiko3go/internal/guilib"
	"github.com/kujirahand/nadesiko3go/internal/imagelib"
	"github.com/kujirahand/nadesiko3go/internal/inilib"
	"github.com/kujirahand/nadesiko3go/internal/mathlib"
	"github.com/kujirahand/nadesiko3go/internal/nodelib"
	"github.com/kujirahand/nadesiko3go/internal/officelib"
	"github.com/kujirahand/nadesiko3go/internal/parser"
	"github.com/kujirahand/nadesiko3go/internal/pdflib"
	"github.com/kujirahand/nadesiko3go/internal/sqlitelib"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/tomllib"
	"github.com/kujirahand/nadesiko3go/internal/version"
	"github.com/kujirahand/nadesiko3go/internal/vm"
	"github.com/webview/webview_go"
)

//go:embed ui/*
var uiFS embed.FS

// appVersion is what the editor reports and what a converted macOS app
// records in its Info.plist.
const appVersion = version.Version

// guiPlugins is the command set a GUI program can use. It goes both into the
// default runtime registry (so that a bundled program compiles and runs with
// the same commands) and into the editor's own registry.
func guiPlugins() []stdlib.Plugin {
	return guiPluginsWith(guilib.New())
}

func guiPluginsWith(guiPlugin *guilib.Plugin) []stdlib.Plugin {
	images := imagelib.New()
	guiPlugin.SetCanvasImageSource(images)
	return []stdlib.Plugin{
		nodelib.New(), csvlib.New(), mathlib.New(), sqlitelib.New(),
		officelib.New(), pdflib.New(), images, tomllib.New(), inilib.New(), guiPlugin,
	}
}

func init() {
	images := imagelib.New()
	gui := guilib.New()
	gui.SetCanvasImageSource(images)
	vm.RegisterPlugin(sqlitelib.New(), officelib.New(), pdflib.New(), images, gui)
}

// RunResult is the JSON structure returned to JavaScript after execution.
type RunResult struct {
	OK         bool               `json:"ok"`
	RunID      uint64             `json:"runId,omitempty"`
	Output     string             `json:"output"`
	Operations []guilib.Operation `json:"operations,omitempty"`
	Error      string             `json:"error,omitempty"`
	// Stopped は停止ボタンで止められたことを表す (#590)。エラーではない。
	Stopped bool `json:"stopped,omitempty"`
}

// AppInfo contains metadata about the running gonako-gui application.
type AppInfo struct {
	Version    string `json:"version"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	HomeDir    string `json:"homeDir"`
	DesktopDir string `json:"desktopDir"`
	// DefaultDir はエディタのデフォルトフォルダ（設定値、なければドキュメントフォルダ）。
	DefaultDir  string `json:"defaultDir"`
	InitialFile string `json:"initialFile,omitempty"`
	// WNako3Version は同梱したブラウザ版なでしこ（wnako3.js）の版（#63）。
	WNako3Version string `json:"wnako3Version,omitempty"`
}

// CommandItem describes a nadesiko command for the command palette/list.
type CommandItem struct {
	Name       string     `json:"name"`
	Type       string     `json:"type"`
	Josi       [][]string `json:"josi"`
	ReturnNone bool       `json:"returnNone,omitempty"`
	Plugin     string     `json:"plugin,omitempty"`
	Category   string     `json:"category,omitempty"`
	Desc       string     `json:"desc,omitempty"`
	Template   string     `json:"template,omitempty"`
	Yomi       string     `json:"yomi,omitempty"`
	File       string     `json:"file,omitempty"`
	Line       int        `json:"line,omitempty"`
	URL        string     `json:"url,omitempty"`
	// DocURL はマニュアルの解説ページ。wnakoの命令一覧で使う（#101）。
	DocURL string `json:"docUrl,omitempty"`
}

// TemplateItem はサンプルのなでしこ3スクリプトファイルを表す。
type TemplateItem struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Desc     string   `json:"desc"`
	Tags     []string `json:"tags"`
	Modes    []string `json:"modes"`
	Code     string   `json:"code"`
}

// parseTemplateMeta はサンプル先頭のメタ情報ヘッダを解析する（#445）。
// 書式は次のとおりで、`###` はなでしこ3のコメント行である。
//
//	### サンプルの説明文
//	### tags = 文法,GUI,CUI
//	### mode = window,cli
//
// ヘッダとして見るのはファイル先頭から、空行でも `###` でも `//` でもない
// 行が現れるまで。1行目のシェバン（`#!...`）は読み飛ばす（gonako 本体も
// シェバンを読み飛ばして実行する）。`=` を含む行でも、キーが tags / mode
// でなければ説明文として扱う（説明文の中の `=` で誤認しないため）。
func parseTemplateMeta(code string) (desc string, tags []string, modes []string) {
	for i, line := range strings.Split(code, "\n") {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		switch {
		case trimmed == "":
			continue
		case i == 0 && strings.HasPrefix(trimmed, "#!"):
			continue
		case strings.HasPrefix(trimmed, "//"):
			continue
		case !strings.HasPrefix(trimmed, "###"):
			return desc, tags, modes
		}
		value := strings.TrimSpace(strings.TrimPrefix(trimmed, "###"))
		if key, content, ok := strings.Cut(value, "="); ok {
			switch strings.TrimSpace(key) {
			case "tags":
				tags = splitTemplateMetaValues(content)
				continue
			case "mode":
				modes = filterTemplateModes(splitTemplateMetaValues(content))
				continue
			}
		}
		if desc == "" {
			desc = value
		}
	}
	return desc, tags, modes
}

// templateModeIDs は実行モードIDの正規集合。
// ui/index.html の select-app-type の値と合わせる。
var templateModeIDs = []string{"window", "newwindow", "cli", "wnako3"}

// filterTemplateModes は正規集合にない実行モードIDを捨てる。
// 誤記した mode だけでひな形がどのモードでも表示されなくなるのを防ぐためで、
// すべて捨てられた場合は空になり「どのモードでも表示」になる。
func filterTemplateModes(values []string) []string {
	filtered := []string{}
	for _, value := range values {
		for _, id := range templateModeIDs {
			if value == id {
				filtered = append(filtered, value)
				break
			}
		}
	}
	return filtered
}

// splitTemplateMetaValues はカンマ区切りのメタ情報の値を分解する。
func splitTemplateMetaValues(value string) []string {
	values := []string{}
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			values = append(values, item)
		}
	}
	return values
}

// FileItem represents a single file or directory in the file browser.
type FileItem struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

// DirListing is returned to JavaScript when browsing directories.
type DirListing struct {
	CurrentDir string     `json:"currentDir"`
	ParentDir  string     `json:"parentDir"`
	Items      []FileItem `json:"items"`
	Error      string     `json:"error,omitempty"`
}

const usage = `gonako-gui - なでしこ3 GUI (軽量WebView)

使い方:
  gonako-gui [オプション] [HTMLフォルダまたはファイル]
  gonako-gui <サブコマンド> [引数...]

サブコマンド (gonako と共通。詳細は gonako-gui help <サブコマンド>):
  run <ファイル>          GUIプログラムをエディタを開かずに直接実行する
  edit [ファイル]         内蔵エディタで開く (引数なし・ファイル直接指定と同じ)
  -e <プログラム> [引数...] その場でプログラムをウィンドウで実行する
  version                 バージョン情報を表示する
  doc <キーワード>        命令やマニュアルを検索する
  doctest [パス...]       DocTestのサンプルを実行して確かめる
  lint <ファイル>         文法をチェックする
  format <ファイル>       コードを整形する
  build <ファイル>        単一の実行ファイルに固める (土台は gonako-gui)
  gengo <ファイル>        Goソースに変換する
  install <ファイル>      bin/に起動用スクリプトを配置する
  compat run|commands     本家との互換性チェック
  help [サブコマンド]     このヘルプ、またはサブコマンドのヘルプを表示する

例:
  gonako-gui                        内蔵の標準エディタUIを起動
  gonako-gui ./my-app/              ./my-app フォルダ内の index.html を表示
  gonako-gui ./my-app/index.html    指定したHTMLファイルを表示
  gonako-gui run ./main.nako3       GUIプログラムをエディタを開かずに直接実行
                                    (指定したファイルは削除されません)
  gonako-gui -dir ./web/ -title "マイアプリ"

オプション:
  -dir string      配信・表示するHTMLフォルダのパス
  -url string      直接開くURL (http:// または https://)
  -version         バージョン情報を表示
  -title string    ウィンドウタイトル (既定: "なでしこ3 (gonako-gui)")
  -width int       ウィンドウの幅 (既定: 1080)
  -height int      ウィンドウの高さ (既定: 720)
  -theme string    テーマ: ライト・ダーク・自動 (light/dark/auto)
  -debug           開発者ツール（デバッグモード）を有効化
  -help, --help    このヘルプを表示
`

// nakoDocURL は命令のマニュアルページのURLを作る。
// マニュアルのページ名は基本的に「プラグイン名/命令名」である。
func nakoDocURL(plugin, name string) string {
	if plugin == "" {
		plugin = "gonako"
	}
	return "https://nadesi.com/v3/doc/index.php?" + url.QueryEscape(plugin+"/"+name)
}

func getCommandList() []CommandItem {
	data, err := fs.ReadFile(uiFS, "ui/command-list.json")
	if err == nil {
		var items []CommandItem
		if err := json.Unmarshal(data, &items); err == nil && len(items) > 0 {
			for i := range items {
				if items[i].DocURL == "" {
					items[i].DocURL = nakoDocURL(items[i].Plugin, items[i].Name)
				}
			}
			return items
		}
	}

	reg := stdlib.NewRegistry(
		nodelib.New(), csvlib.New(), mathlib.New(), sqlitelib.New(),
		officelib.New(), pdflib.New(), imagelib.New(), tomllib.New(), inilib.New(), guilib.New(),
	)
	list := reg.FuncList()
	items := make([]CommandItem, 0, len(list))
	for name, item := range list {
		if item.Type != "func" {
			continue
		}
		items = append(items, CommandItem{
			Name:       name,
			Type:       item.Type,
			Josi:       item.Josi,
			ReturnNone: item.ReturnNone,
			Desc:       fmt.Sprintf("命令『%s』を実行します", name),
			Template:   name,
			DocURL:     nakoDocURL("gonako", name),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})
	return items
}

// getWNakoCommandList は本家ブラウザ版(wnako3)の命令一覧を返す（#101）。
// 一覧は `just copy-nadesiko3`（gen-wnako-command-list.go）が生成する。
func getWNakoCommandList() []CommandItem {
	data, err := fs.ReadFile(uiFS, "ui/command-list-wnako.json")
	if err != nil {
		return []CommandItem{}
	}
	var items []CommandItem
	if err := json.Unmarshal(data, &items); err != nil {
		return []CommandItem{}
	}
	for i := range items {
		items[i].DocURL = nakoDocURL(items[i].Plugin, items[i].Name)
	}
	return items
}

func getTemplateList() []TemplateItem {
	entries, err := fs.ReadDir(uiFS, "ui/samples")
	if err != nil {
		return nil
	}
	var list []TemplateItem
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".nako3") {
			continue
		}
		data, err := fs.ReadFile(uiFS, "ui/samples/"+e.Name())
		if err != nil {
			continue
		}
		code := string(data)
		base := strings.TrimSuffix(e.Name(), ".nako3")
		title := base
		if idx := strings.Index(base, "_"); idx >= 0 {
			title = base[idx+1:]
		}

		// 先頭の `###` ヘッダから説明・タグ・対応モードを読む（#445）。
		// ヘッダが無いファイルは従来どおり先頭の `//` 行を説明とする。
		desc, tags, modes := parseTemplateMeta(code)
		if desc == "" {
			desc = title
			lines := strings.Split(code, "\n")
			if len(lines) > 0 && strings.HasPrefix(lines[0], "//") {
				desc = strings.TrimSpace(strings.TrimPrefix(lines[0], "//"))
			}
		}
		if tags == nil {
			tags = []string{}
		}
		if modes == nil {
			modes = []string{}
		}

		category := "サンプル"
		switch {
		case strings.Contains(base, "こんにちは"):
			category = "基本"
		case strings.Contains(base, "FizzBuzz"):
			category = "制御構文"
		case strings.Contains(base, "計算"):
			category = "データ構造"
		case strings.Contains(base, "ハッシュ") || strings.Contains(base, "ファイル"):
			category = "システム"
		case strings.Contains(base, "CSV"):
			category = "ファイル処理"
		case strings.Contains(base, "Excel"):
			category = "オフィス"
		case strings.Contains(base, "PDF"):
			category = "オフィス"
		case strings.Contains(base, "画像"):
			category = "グラフィック"
		case strings.Contains(base, "ウィンドウ") || strings.Contains(base, "フォーム") || strings.Contains(base, "DOM"):
			category = "GUI"
		}

		// カテゴリは互換のため残し、タグがある場合は先頭のタグを入れる。
		if len(tags) > 0 {
			category = tags[0]
		}
		list = append(list, TemplateItem{
			ID:       base,
			Title:    title,
			Category: category,
			Desc:     desc,
			Tags:     tags,
			Modes:    modes,
			Code:     code,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].ID < list[j].ID
	})
	return list
}

func getDesktopDir() string {
	desktop := deskutil.Dir()
	if fi, err := os.Stat(desktop); err == nil && fi.IsDir() {
		return desktop
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

func listFiles(dirPath string) DirListing {
	if dirPath == "" {
		dirPath = getDefaultFolder()
	} else if dirPath == "$DESKTOP" {
		dirPath = getDesktopDir()
	} else if dirPath == "~" || dirPath == "$HOME" {
		home, err := os.UserHomeDir()
		if err != nil {
			dirPath = "."
		} else {
			dirPath = home
		}
	}
	absPath, err := filepath.Abs(dirPath)
	if err != nil {
		return DirListing{Error: err.Error()}
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		return DirListing{CurrentDir: absPath, ParentDir: filepath.Dir(absPath), Error: err.Error()}
	}

	var items []FileItem
	for _, entry := range entries {
		name := entry.Name()
		// 隠しファイル（"."から始まるファイル）は除外
		if strings.HasPrefix(name, ".") {
			continue
		}
		fullPath := filepath.Join(absPath, name)
		info, err := entry.Info()
		var size int64
		var modTime string
		if err == nil {
			size = info.Size()
			modTime = info.ModTime().Format("2006-01-02 15:04")
		}
		items = append(items, FileItem{
			Name:    name,
			Path:    fullPath,
			IsDir:   entry.IsDir(),
			Size:    size,
			ModTime: modTime,
		})
	}

	// フォルダを先頭に、名前順でソート
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}

	return DirListing{
		CurrentDir: absPath,
		ParentDir:  parent,
		Items:      items,
	}
}

func createNewFolder(dirPath, name string) (string, error) {
	if dirPath == "$DOCUMENTS" {
		dirPath = deskutil.DocumentsDir()
		if dirPath == "" {
			return "", fmt.Errorf("ドキュメントフォルダを取得できません")
		}
	} else if dirPath == "" {
		dirPath = getDefaultFolder()
	} else if dirPath == "$DESKTOP" {
		dirPath = getDesktopDir()
	} else if dirPath == "~" || dirPath == "$HOME" {
		home, err := os.UserHomeDir()
		if err != nil {
			dirPath = "."
		} else {
			dirPath = home
		}
	}
	absDir, err := filepath.Abs(dirPath)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return "", fmt.Errorf("使用できないフォルダ名です: %q", name)
	}
	fullPath := filepath.Join(absDir, name)
	if err := os.Mkdir(fullPath, 0o755); err != nil {
		return "", err
	}
	return fullPath, nil
}

func validFileName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("使用できない名前です: %q", name)
	}
	return nil
}

func createNewFile(dirPath, name string) (string, error) {
	if err := validFileName(name); err != nil {
		return "", err
	}
	if dirPath == "" {
		dirPath = getDefaultFolder()
	} else if dirPath == "$DESKTOP" {
		dirPath = getDesktopDir()
	}
	absDir, err := filepath.Abs(dirPath)
	if err != nil {
		return "", err
	}
	path := filepath.Join(absDir, strings.TrimSpace(name))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return path, nil
}

func renameFile(path, name string) (string, error) {
	if err := validFileName(name); err != nil {
		return "", err
	}
	newPath := filepath.Join(filepath.Dir(path), strings.TrimSpace(name))
	if newInfo, err := os.Lstat(newPath); err == nil {
		oldInfo, oldErr := os.Lstat(path)
		if oldErr != nil {
			return "", oldErr
		}
		// 大文字・小文字を区別しない環境では、変更先が自分自身になる。
		if !os.SameFile(oldInfo, newInfo) || !strings.EqualFold(filepath.Base(path), filepath.Base(newPath)) {
			return "", fmt.Errorf("同名のファイルまたはフォルダが既にあります")
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(path, newPath); err != nil {
		return "", err
	}
	return newPath, nil
}

func deleteFile(path string) error {
	if path == "" || !filepath.IsAbs(path) || filepath.Dir(filepath.Clean(path)) == filepath.Clean(path) {
		return fmt.Errorf("削除できないパスです: %q", path)
	}
	return os.RemoveAll(path)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func revealInFinder(targetPath string) error {
	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		absPath = targetPath
	}

	switch runtime.GOOS {
	case "darwin":
		fi, err := os.Stat(absPath)
		if err == nil && !fi.IsDir() {
			return exec.Command("open", "-R", absPath).Start()
		}
		return exec.Command("open", absPath).Start()
	case "windows":
		return exec.Command("explorer", "/select,", absPath).Start()
	default:
		fi, err := os.Stat(absPath)
		if err == nil && !fi.IsDir() {
			return exec.Command("xdg-open", filepath.Dir(absPath)).Start()
		}
		return exec.Command("xdg-open", absPath).Start()
	}
}

// openExternalURL は外部ブラウザでURLを開く（http/httpsのみ許可）。
func openExternalURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("開けないURLです: %q", rawURL)
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	return runExternalLauncher(cmd)
}

// runExternalLauncher はブラウザへURLを渡すランチャーの終了結果を返す。
// open / rundll32 / xdg-open はブラウザ本体ではなく短時間で終了する委譲用プロセスなので、
// 終了まで待つことで起動後の失敗を呼び出し元へ通知し、同時に子プロセスも回収する。
func runExternalLauncher(cmd *exec.Cmd) error {
	return cmd.Run()
}

// parseGUIRunArgs は公開コマンド `gonako-gui run` の引数を検証する。
// 実行する .nako3 ファイルをちょうど1つだけ受け付ける (Issue #482)。
func parseGUIRunArgs(args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("実行する .nako3 ファイルを1つ指定してください")
	}
	if strings.HasPrefix(args[0], "-") {
		return "", fmt.Errorf("オプションは指定できません。ファイルを指定してください: %s", args[0])
	}
	return args[0], nil
}

// prepareGUIRun は `gonako-gui run` で指定されたファイルを確認し、
// 絶対パスと、そのファイルのあるフォルダ (作業ディレクトリ) を返す。
// 作業ディレクトリは、エディタの「ウィンドウ(GUI)」モードが子プロセスの
// 作業ディレクトリをファイルのフォルダにすることに合わせたものである。
// 相対パスの画像や設定ファイルは、ファイルのあるフォルダから解決される。
func prepareGUIRun(sourcePath string) (absPath, workDir string, err error) {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("指定されたパス『%s』が見つかりません: %w", sourcePath, err)
	}
	if info.IsDir() {
		return "", "", fmt.Errorf("プログラムのファイルを指定してください: %s", sourcePath)
	}
	absPath, err = filepath.Abs(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("ファイルの場所が分かりません: %w", err)
	}
	return absPath, filepath.Dir(absPath), nil
}

// isGUIRunCommand は引数の先頭が公開サブコマンド run かを返す。
// 第1引数がちょうど run のときだけサブコマンドになる。run という名前の
// フォルダやファイルは ./run のようにパスで指定する（docs/gonako-gui.md）。
func isGUIRunCommand(args []string) bool {
	return len(args) > 0 && args[0] == "run"
}

// runGUIProgram は `gonako-gui run <ファイル>` の本体である。エディタを
// 開かず、指定されたGUIプログラムを専用ウィンドウで直接実行する。
// 利用者が指定したファイルは削除しない。ウィンドウを開く前に、GUI命令を
// 含むレジストリでコンパイルだけを行い、文法や命令のエラーは呼び出し元へ
// 返す。main はそれを reportGUIRunError で届け、終了コード1で終わる。
// ウィンドウの中だけにエラーが出ると、AIエージェントやスクリプトから
// 失敗を検出できないため、標準エラーへ書けるときは必ず書く。
func runGUIProgram(args []string) error {
	sourcePath, err := parseGUIRunArgs(args)
	if err != nil {
		return err
	}
	absPath, workDir, err := prepareGUIRun(sourcePath)
	if err != nil {
		return err
	}
	data, err := readStandaloneWindowSource(absPath, false)
	if err != nil {
		return fmt.Errorf("プログラムを読み込めません: %w", err)
	}
	registry := stdlib.NewRegistry(guiPlugins()...)
	if _, err := vm.CompileWithRegistry(string(data), absPath, registry); err != nil {
		return err
	}
	if err := os.Chdir(workDir); err != nil {
		return fmt.Errorf("作業ディレクトリ %q に移動できません: %w", workDir, err)
	}
	runStandaloneWindowProgram(data, filepath.Base(absPath), absPath)
	return nil
}

// runGUIInline は `gonako-gui -e <プログラム> [引数...]` の本体である。
// run と同じく、ウィンドウを開く前にコンパイルだけを行い、エラーは
// 呼び出し元へ返す。プログラムの後の引数は『コマンドライン』として渡す。
func runGUIInline(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("実行するプログラムを指定してください")
	}
	code := args[0]
	registry := stdlib.NewRegistry(guiPlugins()...)
	if _, err := vm.CompileWithRegistry(code, "main.nako3", registry); err != nil {
		return err
	}
	runStandaloneWindowProgramWithArgs([]byte(code), "なでしこ3", "main.nako3", args[1:])
	return nil
}

func main() {
	// 実行ファイルに変換されたアプリなら、エディタではなくそのアプリを動かす
	if runBundledApp() {
		return
	}

	// GUIを起動しないサブコマンド (help / version / doc / doctest / lint /
	// format / build / gengo / install / compat) と、サブコマンドごとの
	// --help は、フラグ解析の前に処理する (Issue #551)。
	if name, ok := isSubcommandHelp(os.Args[1:]); ok {
		fmt.Print(subcommandUsage[name])
		return
	}
	if handled, err := runSubcommand(os.Args[1:], os.Stdout, os.Stderr); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// 公開コマンド `gonako-gui run <ファイル>` はエディタを開かずに
	// GUIプログラムを直接実行する (Issue #482)。それ以外の引数は従来どおり。
	// 第1引数がちょうど run のときだけサブコマンドにする (Issue #512)。
	if isGUIRunCommand(os.Args[1:]) {
		initClipboard()
		if err := runGUIProgram(os.Args[2:]); err != nil {
			reportGUIRunError(err)
			os.Exit(1)
		}
		return
	}

	// `gonako-gui -e <プログラム> [引数...]` は、その場でプログラムを
	// 専用ウィンドウで実行する (gonako -e の GUI版、Issue #551)。
	if len(os.Args) > 1 && os.Args[1] == "-e" {
		initClipboard()
		if err := runGUIInline(os.Args[2:]); err != nil {
			reportGUIRunError(err)
			os.Exit(1)
		}
		return
	}

	// `gonako-gui edit [ファイル]` は内蔵エディタで開く明示形 (Issue #551)。
	// edit を取り除いて、従来の引数処理にそのまま渡す。
	guiArgs := os.Args[1:]
	if len(guiArgs) > 0 && guiArgs[0] == "edit" {
		guiArgs = guiArgs[1:]
	}

	flags := flag.NewFlagSet("gonako-gui", flag.ExitOnError)
	flags.Usage = func() {
		fmt.Print(usage)
	}

	versionFlag := flags.Bool("version", false, "バージョン情報を表示")
	dirFlag := flags.String("dir", "", "配信するHTMLフォルダのパス")
	urlFlag := flags.String("url", "", "開くURL")
	titleFlag := flags.String("title", "なでしこ3 (gonako-gui)", "ウィンドウタイトル")
	widthFlag := flags.Int("width", 1080, "ウィンドウの幅")
	heightFlag := flags.Int("height", 720, "ウィンドウの高さ")
	themeFlag := flags.String("theme", "", "テーマ（ライト・ダーク・自動）")
	debugFlag := flags.Bool("debug", os.Getenv("GONAKO_DEBUG") == "1", "デバッグモード有効化")
	// エディタの「ウィンドウ(GUI)」実行モードが自分自身を子プロセスとして
	// 起動するための内部専用フラグ。利用者が直接使うものではない（#97）。
	runWindowFlag := flags.String("run-window", "", "")
	runWindowTitleFlag := flags.String("run-window-title", "", "")
	runWindowNameFlag := flags.String("run-window-name", "", "")
	// 保存前のプログラムであることを子へ伝える内部専用フラグ（#542）。
	runWindowUnsavedFlag := flags.Bool("run-window-unsaved", false, "")
	// エディタの「ブラウザ(wnako3)」実行モード用の内部専用フラグ（#63）。
	// タイトルと元のファイル名は -run-window-title / -run-window-name を共用する。
	runWNako3Flag := flags.String("run-wnako3", "", "")

	if err := flags.Parse(guiArgs); err != nil {
		os.Exit(1)
	}
	if *versionFlag {
		showGUIVersion()
		return
	}
	initClipboard()
	explicitFlags := map[string]bool{}
	flags.Visit(func(item *flag.Flag) { explicitFlags[item.Name] = true })

	if *runWindowFlag != "" {
		runStandaloneWindow(*runWindowFlag, *runWindowTitleFlag, *runWindowNameFlag, *runWindowUnsavedFlag)
		return
	}
	if *runWNako3Flag != "" {
		runWNako3Window(*runWNako3Flag, *runWindowTitleFlag, *runWindowNameFlag)
		return
	}

	initialWorkingDir, _ := os.Getwd()
	targetDir := *dirFlag
	targetURL := *urlFlag
	startPage := "index.html"
	var initialFile string

	// 位置引数の処理
	if flags.NArg() > 0 && targetDir == "" && targetURL == "" {
		arg := flags.Arg(0)
		if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
			targetURL = arg
		} else {
			info, err := os.Stat(arg)
			if err != nil {
				fmt.Fprintf(os.Stderr, "指定されたパス『%s』が見つかりません: %v\n", arg, err)
				os.Exit(1)
			}
			if info.IsDir() {
				targetDir = arg
			} else {
				ext := strings.ToLower(filepath.Ext(arg))
				if ext == ".html" || ext == ".htm" {
					targetDir = filepath.Dir(arg)
					startPage = filepath.Base(arg)
				} else {
					// .nako3 やテキストファイルは内蔵エディタで開く
					absPath, err := filepath.Abs(arg)
					if err == nil {
						initialFile = absPath
					} else {
						initialFile = arg
					}
				}
			}
		}
	}

	editorMode := targetDir == "" && targetURL == ""
	windowSettings := defaultWindowSettings(*titleFlag, *widthFlag, *heightFlag)
	if editorMode {
		editorSettings, err := loadEditorSettings()
		if err != nil {
			fmt.Fprintf(os.Stderr, "エディタの設定を読めません（既定値で起動します）: %v\n", err)
		}
		windowSettings.Theme = editorSettings.Theme
	}
	if targetDir != "" {
		fromFile, found, err := loadWindowSettingsFromDir(targetDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if found {
			windowSettings = mergeWindowSettings(windowSettings, fromFile)
		}
	}
	// 明示したコマンドラインオプションはindex.jsonより優先する。
	if explicitFlags["title"] {
		windowSettings.HasTitle, windowSettings.Title = true, *titleFlag
	}
	if explicitFlags["width"] {
		windowSettings.HasSize, windowSettings.Width = true, *widthFlag
	}
	if explicitFlags["height"] {
		windowSettings.HasSize, windowSettings.Height = true, *heightFlag
	}
	if explicitFlags["theme"] {
		theme, err := guilib.NormalizeWindowTheme(*themeFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		windowSettings.HasTheme, windowSettings.Theme = true, theme
	}

	var handler http.Handler
	if targetDir != "" {
		absDir, err := filepath.Abs(targetDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "パスの解決に失敗しました: %v\n", err)
			os.Exit(1)
		}
		handler = newSiteHandler(os.DirFS(absDir))
	} else if targetURL == "" {
		// 組み込みUIファイルをHTTPサーバーで配信
		subFS, err := fs.Sub(uiFS, "ui")
		if err != nil {
			fmt.Fprintf(os.Stderr, "UIアセットの読み込みに失敗しました: %v\n", err)
			os.Exit(1)
		}
		handler = newSiteHandler(subFS)
	}

	// -url は非特権のplain window。Bindもtheme同期も登録しない。
	if targetURL != "" {
		w, err := newPlainWindow(*debugFlag, windowSettings)
		if err != nil {
			fmt.Fprintf(os.Stderr, "WebViewの初期化に失敗しました: %v\n", err)
			os.Exit(1)
		}
		defer w.Destroy()
		w.Navigate(targetURL)
		w.Run()
		return
	}

	server, err := startOwnedServer(handler)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	tw, err := newTrustedWindowWithServer(*debugFlag, server, windowSettings)
	if err != nil {
		server.Close()
		fmt.Fprintf(os.Stderr, "WebViewの初期化に失敗しました: %v\n", err)
		os.Exit(1)
	}
	defer tw.Close()

	// エディタ実行は停止ボタンで止められるので、命令数の上限は外す (#590)
	guiRuntime := &guiSession{window: newNativeWindowController(tw.Window), noInstructionLimit: true}
	directWindow := newDirectNativeWindowController(tw.Window)

	// wnako3（ブラウザ版なでしこ）のローダーとGo命令ブリッジ（#63）。
	forceWNako3 := false
	if targetDir != "" {
		if data, err := os.ReadFile(filepath.Join(targetDir, windowConfigFile)); err == nil {
			forceWNako3 = wnako3ConfigFromIndexJSON(data)
		}
	}
	bridge := installWNako3(tw.Window, newWNako3PageConfig(forceWNako3), guiRuntime.window, nil)

	// 特権ブリッジ（ファイル操作・コード実行・ダイアログ等）は、policy設定に
	// 成功した保護windowにだけ登録する。Bind失敗はこの時点で起動を止める。
	if targetURL == "" {
		bindPrivilegedBridge(tw.Window, guiRuntime, directWindow, initialWorkingDir, initialFile, editorMode)
	}
	if err := tw.BindErr(); err != nil {
		fmt.Fprintf(os.Stderr, "特権Bindを登録できません: %v\n", err)
		tw.Close()
		os.Exit(1)
	}

	if err := tw.Navigate("/" + startPage); err != nil {
		fmt.Fprintf(os.Stderr, "ウィンドウを開けません: %v\n", err)
		tw.Close()
		os.Exit(1)
	}
	tw.Window.Run()

	// ウィンドウを閉じたら、応答を待っているダイアログを先に打ち切る。
	// 打ち切らないと、ダイアログ待ちの実行が execMu・b.mu を握ったまま残り、
	// close() のVM退役（#363）がそこでブロックして後始末が進まない。
	// 打ち切れば execMu・b.mu が解放され、close() まで到達できる。
	bridge.cancelPendingDialogs()
	guiRuntime.cancelPendingDialogs()

	// ウィンドウを閉じたら、保持していた実行と常駐VMを退役させる（#363）。
	guiRuntime.close()
	bridge.close()
}

// nakoRunLocation は実行するソース名と作業ディレクトリを決める。
// 詳細は runcwd.NakoRunLocation を参照。
func nakoRunLocation(filePath, initialWorkingDir string) (runFile, workDir string) {
	return runcwd.NakoRunLocation(filePath, initialWorkingDir)
}

// editorSourcePath はエディタが実行するプログラムの、取り込み解決の起点を返す。
// まだ保存していない（ファイルパスが空の）ときは parser.UnsavedSourcePath を返し、
// フォルダを基準にする取り込みは先に保存するよう促すエラーにする（#542）。
// 保存済みなら空文字を返し、実行するファイル自身を起点にする。
func editorSourcePath(filePath string) string {
	if filePath == "" {
		return parser.UnsavedSourcePath
	}
	return ""
}

// bindPrivilegedBridge はエディタや独自HTML(-dir指定)の信頼できるUIへ
// 公開するGo側APIをまとめてBindする。ファイル操作やコード実行を含むため、
// 外部URL(-url)を表示するウィンドウでは呼んではいけない（#183）。
func bindPrivilegedBridge(w *webview.Protected, guiRuntime *guiSession, directWindow *directNativeWindowController, initialWorkingDir, initialFile string, editorMode bool) {
	// Go ↔ JavaScript バインディング: 独自HTMLから使う従来の実行API
	_ = w.Bind("runNakoCode", func(code string) string {
		result := guiRuntime.runWithWindow(code, "gui.nako3", false, nil, nil, directWindow)
		b, _ := json.Marshal(result)
		return string(b)
	})
	_ = w.Bind("startNakoCode", func(code string) uint64 {
		return guiRuntime.start(code, "gui.nako3", false, nil, nil)
	})

	// 実行中のプログラムへ停止を要求する (#590)
	_ = w.Bind("stopNakoRun", func(runID uint64) bool {
		return guiRuntime.stopRun(runID)
	})

	// 内蔵エディタ用。ファイル位置とウィンドウ表示モードも受け取る。
	// CWDはプロセス全体で共有されるため、ここではos.Chdirしない。決めた
	// 作業ディレクトリをrunWithWindowInDirへ渡し、移動と復元はexecMuで
	// 直列化した内側（実行中）で行う。
	// 相対パスの絶対化は呼び出し時点のプロセスCWDを使い、実行中のCWD変更とは同期しない。
	_ = w.Bind("runNakoFile", func(code string, filePath string, windowMode bool) string {
		runFile, workDir := nakoRunLocation(filePath, initialWorkingDir)

		// 「母艦」はエディタ内蔵実行（インライン・コマンドライン）では実際の
		// エディタウィンドウを動かさない疑似コントローラーを使う（#97）。
		result := guiRuntime.runWithWindowSource(code, runFile, editorSourcePath(filePath), windowMode, nil, nil, newVirtualWindowController(), workDir)
		b, _ := json.Marshal(result)
		return string(b)
	})

	// ダイアログを使うプログラムはWebViewのUIスレッドを塞がないよう、
	// バックグラウンドで実行してHTML側から進捗を取得する。
	// CWDはプロセス全体で共有されるため、ここではos.Chdirせず、決めた
	// 作業ディレクトリをstartWithWindowへ渡す。実際の移動と復元は実行
	// goroutine側がexecMuで直列化した内側で行う。
	// 相対パスの絶対化は呼び出し時点のプロセスCWDを使い、実行中のCWD変更とは同期しない。
	_ = w.Bind("startNakoFile", func(code string, filePath string, windowMode bool) uint64 {
		runFile, workDir := nakoRunLocation(filePath, initialWorkingDir)
		return guiRuntime.startWithWindowSource(code, runFile, editorSourcePath(filePath), windowMode, nil, nil, newVirtualWindowController(), workDir)
	})

	// 「ウィンドウ(GUI)」実行モード。エディタとは別プロセス・別ウィンドウで
	// プログラムを動かす（#97）。これにより『母艦のウィンドウ変更』は
	// 新しいウィンドウ自身に効き、エディタのウィンドウには影響しない。
	_ = w.Bind("runNakoInNewWindow", func(code string, filePath string) string {
		result := launchNakoWindowProcess(code, filePath)
		b, _ := json.Marshal(result)
		return string(b)
	})

	// 「ブラウザ(wnako3)」実行モード。別プロセス・別ウィンドウで、
	// プログラムをブラウザ版なでしこ（タートル付き）として動かす（#63）。
	_ = w.Bind("runNakoInWNako3", func(code string, filePath string) string {
		result := launchWNako3WindowProcess(code, filePath)
		b, _ := json.Marshal(result)
		return string(b)
	})

	_ = w.Bind("pollNakoRun", func(runID uint64) string {
		status := guiRuntime.poll(runID)
		b, _ := json.Marshal(status)
		return string(b)
	})

	_ = w.Bind("resolveNakoDialog", func(runID, dialogID uint64, text string, accepted bool) bool {
		return guiRuntime.resolveDialog(runID, dialogID, text, accepted)
	})

	// ページのリロード・移動で、応答を待っているダイアログを打ち切る。
	// 打ち切らないと、待機中の実行が execMu を握ったままになり、次の実行が
	// デッドロックする（→ beforeunload / pagehide から呼ぶ）。
	// 特権ブリッジの一部なので、外部URL(-url)のページには公開しない（#183）。
	_ = w.Bind("cancelNakoDialogs", func() {
		guiRuntime.cancelPendingDialogs()
	})

	// Go ↔ JavaScript バインディング: 文法チェック・自動整形（#118）。
	// どちらも実行はせず構文解析だけを行う。
	_ = w.Bind("checkNakoSyntax", func(code, filePath string) string {
		res := checkNakoSyntax(code, filePath, lintModeGonako)
		b, _ := json.Marshal(res)
		return string(b)
	})
	// 独自HTMLからも呼ばれるので、formatNakoCodeは2引数のまま残し、
	// コロン記法への変換は別名のAPIにする（#120）。
	_ = w.Bind("formatNakoCode", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, false, lintModeGonako)
		b, _ := json.Marshal(res)
		return string(b)
	})
	_ = w.Bind("formatNakoCodeColon", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, true, lintModeGonako)
		b, _ := json.Marshal(res)
		return string(b)
	})
	// 実行モードがブラウザ(wnako3)のときは、wnako3の命令一覧で構文解析する（#301）。
	// 既存APIの引数を変えないよう、こちらも別名のAPIにする。
	_ = w.Bind("checkWNakoSyntax", func(code, filePath string) string {
		res := checkNakoSyntax(code, filePath, lintModeWNako)
		b, _ := json.Marshal(res)
		return string(b)
	})
	// DocTestは文法チェックの応答では始めだけ返し、結果はポーリングで渡す。
	// Bindの中で実行完了を待つと、UIスレッドが止まってエディタが固まる（#516）。
	_ = w.Bind("pollEditorDocTest", func(runID uint64) string {
		status := editorlint.Poll(runID)
		b, _ := json.Marshal(status)
		return string(b)
	})
	_ = w.Bind("formatWNakoCode", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, false, lintModeWNako)
		b, _ := json.Marshal(res)
		return string(b)
	})
	_ = w.Bind("formatWNakoCodeColon", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, true, lintModeWNako)
		b, _ := json.Marshal(res)
		return string(b)
	})

	// エディタのテーマ（#112）。変更はすぐ画面へ反映し、設定ファイルへ保存する。
	if editorMode {
		_ = w.Bind("getEditorTheme", func() string {
			return windowTheme(w.Window())
		})
		_ = w.Bind("setEditorTheme", func(theme string) (string, error) {
			normalized, err := guilib.NormalizeWindowTheme(theme)
			if err != nil {
				return "", err
			}
			if err := applyWindowTheme(w, normalized); err != nil {
				return "", err
			}
			if err := saveEditorTheme(normalized); err != nil {
				return normalized, err
			}
			return normalized, nil
		})

		// エディタのデフォルトフォルダ（#554）。設定値と実効値を返す。
		editorDefaultFolderJSON := func() string {
			settings, _ := loadEditorSettings()
			b, _ := json.Marshal(map[string]string{
				"folder":    settings.DefaultFolder,
				"effective": getDefaultFolder(),
			})
			return string(b)
		}
		_ = w.Bind("getEditorDefaultFolder", editorDefaultFolderJSON)
		_ = w.Bind("setEditorDefaultFolder", func(folder string) (string, error) {
			// 空文字列は「未設定に戻す」。それ以外は実在する絶対パスのフォルダだけ許可する。
			if folder != "" {
				if !filepath.IsAbs(folder) {
					return "", fmt.Errorf("フォルダは絶対パスで指定してください: %q", folder)
				}
				fi, err := os.Stat(folder)
				if err != nil || !fi.IsDir() {
					return "", fmt.Errorf("フォルダが見つかりません: %q", folder)
				}
				folder = filepath.Clean(folder)
			}
			if err := saveEditorDefaultFolder(folder); err != nil {
				return "", err
			}
			return editorDefaultFolderJSON(), nil
		})
		_ = w.Bind("chooseEditorDefaultFolder", func() string {
			path, err := guilib.FolderDialog(getDefaultFolder())
			if err != nil {
				return ""
			}
			return path
		})
	}

	// WKWebViewではアプリの起動形態によって標準のコピー＆ペーストが
	// textareaまで届かないため、メインエディタ用にOSクリップボードを公開する。
	_ = w.Bind("readClipboardText", readClipboardText)
	_ = w.Bind("writeClipboardText", writeClipboardText)

	// Go ↔ JavaScript バインディング: 画面部品イベントを実行中のVMへ返す
	// イベント処理も通常実行と同じく非同期。ハンドラ内のダイアログに
	// 画面が応答できるようにするため（#59）、戻り値はポーリング用のIDだけ。
	_ = w.Bind("startNakoEvent", func(runID uint64, handle int, event string, payload guilib.EventPayload) string {
		started := guiRuntime.startEvent(runID, handle, event, payload)
		b, _ := json.Marshal(started)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: 本体終了後もタイマーを発火させる
	// ポンプ (#528)。イベントと同じく非同期で、戻り値はポーリング用のIDだけ。
	_ = w.Bind("pumpNakoTimers", func(runID uint64) string {
		started := guiRuntime.startPump(runID)
		b, _ := json.Marshal(started)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: アプリケーション情報
	_ = w.Bind("getAppInfo", func() string {
		home, _ := os.UserHomeDir()
		info := AppInfo{
			Version:     appVersion,
			OS:          runtime.GOOS,
			Arch:        runtime.GOARCH,
			HomeDir:     home,
			DesktopDir:  getDesktopDir(),
			DefaultDir:  getDefaultFolder(),
			InitialFile: initialFile,

			WNako3Version: readWNako3Info().Version,
		}
		b, _ := json.Marshal(info)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: 命令一覧取得
	_ = w.Bind("getCommandList", func() string {
		items := getCommandList()
		b, _ := json.Marshal(items)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: wnako(本家ブラウザ版)の命令一覧取得(#101)
	_ = w.Bind("getWNakoCommandList", func() string {
		items := getWNakoCommandList()
		b, _ := json.Marshal(items)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: ひな形一覧取得 (cmd/gonako-gui/ui/samples/*.nako3 から自動取得)
	_ = w.Bind("getTemplateList", func() string {
		templates := getTemplateList()
		b, _ := json.Marshal(templates)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: ファイル一覧取得
	_ = w.Bind("listFiles", func(dirPath string) string {
		listing := listFiles(dirPath)
		b, _ := json.Marshal(listing)
		return string(b)
	})
	_ = w.Bind("createNewFile", func(dirPath, name string) string {
		path, err := createNewFile(dirPath, name)
		b, _ := json.Marshal(map[string]any{"ok": err == nil, "path": path, "error": errorString(err)})
		return string(b)
	})
	_ = w.Bind("renameFile", func(path, name string) string {
		newPath, err := renameFile(path, name)
		b, _ := json.Marshal(map[string]any{"ok": err == nil, "path": newPath, "error": errorString(err)})
		return string(b)
	})
	_ = w.Bind("deleteFile", func(path string) string {
		err := deleteFile(path)
		b, _ := json.Marshal(map[string]any{"ok": err == nil, "error": errorString(err)})
		return string(b)
	})
	_ = w.Bind("relativeFilePath", func(base, path string) (string, error) {
		return filepath.Rel(base, path)
	})

	// Go ↔ JavaScript バインディング: ファイル判定と読み込み。
	// バイナリは読み取り専用、Shift_JIS/EUC-JPは確認なしでUTF-8へ変換して返す。
	_ = w.Bind("readFile", func(path string) string {
		res := readEditorFile(path)
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: ファイル保存
	_ = w.Bind("saveFile", func(path, content, encoding string) string {
		err := writeEditorFile(path, content, encoding)
		res := struct {
			OK    bool   `json:"ok"`
			Path  string `json:"path"`
			Error string `json:"error,omitempty"`
		}{
			Path: path,
		}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: OSファイル選択ダイアログ
	_ = w.Bind("showOpenFileDialog", func(defaultDir string) string {
		path, err := showOpenFileDialog(defaultDir)
		res := struct {
			OK       bool   `json:"ok"`
			Path     string `json:"path,omitempty"`
			Canceled bool   `json:"canceled,omitempty"`
			Error    string `json:"error,omitempty"`
		}{}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else if path == "" {
			res.OK = true
			res.Canceled = true
		} else {
			res.OK = true
			res.Path = path
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: OSファイル保存ダイアログ
	_ = w.Bind("showSaveFileDialog", func(defaultDir, defaultName string) string {
		path, err := showSaveFileDialog(defaultDir, defaultName)
		res := struct {
			OK       bool   `json:"ok"`
			Path     string `json:"path,omitempty"`
			Canceled bool   `json:"canceled,omitempty"`
			Error    string `json:"error,omitempty"`
		}{}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else if path == "" {
			res.OK = true
			res.Canceled = true
		} else {
			res.OK = true
			res.Path = path
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: 新規プロジェクトのメインファイル作成
	_ = w.Bind("createProjectMainFile", func(dirPath string) string {
		fullPath, err := createProjectMainFile(dirPath)
		res := struct {
			OK    bool   `json:"ok"`
			Path  string `json:"path,omitempty"`
			Error string `json:"error,omitempty"`
		}{}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else {
			res.OK = true
			res.Path = fullPath
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: 新規フォルダ作成
	_ = w.Bind("createNewFolder", func(dirPath, name string) string {
		fullPath, err := createNewFolder(dirPath, name)
		res := struct {
			OK    bool   `json:"ok"`
			Path  string `json:"path,omitempty"`
			Error string `json:"error,omitempty"`
		}{}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else {
			res.OK = true
			res.Path = fullPath
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: AI開発用プロジェクト作成
	_ = w.Bind("createAIProject", func(dirPath string) string {
		projectPath, files, err := createAIProject(dirPath)
		res := struct {
			OK    bool     `json:"ok"`
			Path  string   `json:"path,omitempty"`
			Files []string `json:"files,omitempty"`
			Error string   `json:"error,omitempty"`
		}{
			Path:  projectPath,
			Files: aiProjectFileNames(files),
		}
		if err != nil {
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: OSファイラーで表示 (Finder / Explorer)
	_ = w.Bind("revealInFinder", func(targetPath string) string {
		err := revealInFinder(targetPath)
		res := struct {
			OK    bool   `json:"ok"`
			Error string `json:"error,omitempty"`
		}{}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: 現在のフォルダでターミナルを開く (#325)
	_ = w.Bind("openTerminal", func(targetPath string) string {
		err := openTerminal(targetPath)
		res := struct {
			OK    bool   `json:"ok"`
			Error string `json:"error,omitempty"`
		}{}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: 外部ブラウザでURLを開く（Webマニュアルの詳細リンクなど）
	_ = w.Bind("openExternalURL", func(targetURL string) string {
		err := openExternalURL(targetURL)
		res := struct {
			OK    bool   `json:"ok"`
			Error string `json:"error,omitempty"`
		}{}
		if err != nil {
			res.OK = false
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		b, _ := json.Marshal(res)
		return string(b)
	})

	// Go ↔ JavaScript バインディング: フォルダを実行ファイルに変換
	_ = w.Bind("buildAppFromFolder", func(folderPath, entryPath, outPath, title string) string {
		res := buildAppFromFolder(folderPath, entryPath, outPath, title)
		b, _ := json.Marshal(res)
		return string(b)
	})

	// 重い変換処理はバックグラウンドで実行し、UIからポーリングする (#597)。
	_ = w.Bind("startBuildAppFromFolder", func(folderPath, entryPath, outPath, title string) uint64 {
		return startBuildJob(func() string {
			res := buildAppFromFolder(folderPath, entryPath, outPath, title)
			b, _ := json.Marshal(res)
			return string(b)
		})
	})

	// Go ↔ JavaScript バインディング: Go言語でビルド (gogen)
	_ = w.Bind("buildWithGo", func(sourcePath, outPath string, guiApp bool) string {
		res := buildWithGo(sourcePath, outPath, guiApp)
		b, _ := json.Marshal(res)
		return string(b)
	})

	_ = w.Bind("startBuildWithGo", func(sourcePath, outPath string, guiApp bool) uint64 {
		return startBuildJob(func() string {
			res := buildWithGo(sourcePath, outPath, guiApp)
			b, _ := json.Marshal(res)
			return string(b)
		})
	})

	// Go ↔ JavaScript バインディング: Go言語でビルドのヘルプ本文
	_ = w.Bind("getGoBuildNativeHelp", func() string {
		return goBuildNativeHelp()
	})

	_ = w.Bind("pollBuildJob", func(jobID uint64) string {
		return pollBuildJob(jobID)
	})
}

// clipboardReady は initClipboard での golang.design/x/clipboard の初期化に
// 成功したかどうかを示す。OSのサブプロセス（PowerShellなど）を都度起動する
// 実装だとウィンドウのちらつきや文字コード不一致による文字化けが起きるため、
// OSクリップボードAPIを直接叩くこのライブラリに置き換えている。
var clipboardReady bool

// initClipboard はクリップボード機能を初期化する。失敗してもGUI自体は
// 継続できるようにし、以後のクリップボード操作でエラーを返すだけにする。
func initClipboard() {
	if err := clipboard.Init(); err != nil {
		fmt.Fprintf(os.Stderr, "クリップボード機能の初期化に失敗しました: %v\n", err)
		return
	}
	clipboardReady = true
}

func readClipboardText() (string, error) {
	if !clipboardReady {
		return "", fmt.Errorf("クリップボード機能が利用できません")
	}
	b, err := clipboard.Read(context.Background(), clipboard.FmtText)
	if err != nil {
		return "", fmt.Errorf("クリップボードを読み込めません: %w", err)
	}
	return string(b), nil
}

func writeClipboardText(text string) error {
	if !clipboardReady {
		return fmt.Errorf("クリップボード機能が利用できません")
	}
	if _, err := clipboard.Write(context.Background(), clipboard.FmtText, []byte(text)); err != nil {
		return fmt.Errorf("クリップボードへ書き込めません: %w", err)
	}
	return nil
}
