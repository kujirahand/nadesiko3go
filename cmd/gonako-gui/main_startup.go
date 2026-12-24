package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/guilib"
)

// startupTarget は起動時に開く対象である。main の位置引数の処理で決まる。
type startupTarget struct {
	targetDir   string
	targetURL   string
	startPage   string
	initialFile string
}

// classifyPositionalArg は -dir / -url の値と位置引数から、開く対象を決める。
// -dir と -url がどちらも空で、位置引数があるときだけ先頭の位置引数を見る。
// http:// / https:// はURL、フォルダはそのフォルダ、.html / .htm はその
// フォルダと開始ページ、それ以外のファイルは内蔵エディタで開くファイルにする。
// パスが存在しないときはエラーを返す。
func classifyPositionalArg(args []string, targetDir, targetURL string) (startupTarget, error) {
	target := startupTarget{targetDir: targetDir, targetURL: targetURL, startPage: "index.html"}
	if len(args) == 0 || targetDir != "" || targetURL != "" {
		return target, nil
	}
	arg := args[0]
	if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
		target.targetURL = arg
		return target, nil
	}
	info, err := os.Stat(arg)
	if err != nil {
		return target, fmt.Errorf("指定されたパス『%s』が見つかりません: %w", arg, err)
	}
	if info.IsDir() {
		target.targetDir = arg
		return target, nil
	}
	ext := strings.ToLower(filepath.Ext(arg))
	if ext == ".html" || ext == ".htm" {
		target.targetDir = filepath.Dir(arg)
		target.startPage = filepath.Base(arg)
		return target, nil
	}
	// .nako3 やテキストファイルは内蔵エディタで開く
	absPath, err := filepath.Abs(arg)
	if err == nil {
		target.initialFile = absPath
	} else {
		target.initialFile = arg
	}
	return target, nil
}

// readIndexJSON は dir 直下の index.json を読み、中身をそのまま返す。
// ファイルが無いときは (nil, false, nil) を返す。中身の解釈はしない。
func readIndexJSON(dir string) ([]byte, bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, windowConfigFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%sを読めません: %w", windowConfigFile, err)
	}
	return data, true, nil
}

// resolveWindowSettings は起動時のウィンドウ設定を合成する。
// 既定値 → エディタモードならエディタ設定のテーマ → targetDir の index.json
// → 明示したコマンドラインオプション、の順に重ねる。
// 読んだ index.json の中身も返す（wnako3 の判定に使い回して二重読みを避ける）。
// targetDir が空、または index.json が無いときは nil を返す。
func resolveWindowSettings(targetDir string, editorMode bool, title string, width, height int, theme string, explicitFlags map[string]bool) (guilib.WindowSettings, []byte, error) {
	windowSettings := defaultWindowSettings(title, width, height)
	if editorMode {
		editorSettings, err := loadEditorSettings()
		if err != nil {
			fmt.Fprintf(os.Stderr, "エディタの設定を読めません（既定値で起動します）: %v\n", err)
		}
		windowSettings.Theme = editorSettings.Theme
	}
	var indexJSON []byte
	if targetDir != "" {
		data, found, err := readIndexJSON(targetDir)
		if err != nil {
			return guilib.WindowSettings{}, nil, err
		}
		if found {
			fromFile, err := guilib.DecodeWindowSettings(data)
			if err != nil {
				return guilib.WindowSettings{}, nil, err
			}
			windowSettings = mergeWindowSettings(windowSettings, fromFile)
			indexJSON = data
		}
	}
	// 明示したコマンドラインオプションはindex.jsonより優先する。
	if explicitFlags["title"] {
		windowSettings.HasTitle, windowSettings.Title = true, title
	}
	if explicitFlags["width"] {
		windowSettings.HasSize, windowSettings.Width = true, width
	}
	if explicitFlags["height"] {
		windowSettings.HasSize, windowSettings.Height = true, height
	}
	if explicitFlags["theme"] {
		normalized, err := guilib.NormalizeWindowTheme(theme)
		if err != nil {
			return guilib.WindowSettings{}, nil, err
		}
		windowSettings.HasTheme, windowSettings.Theme = true, normalized
	}
	return windowSettings, indexJSON, nil
}
