package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/kujirahand/nadesiko3go/internal/editorlint"
	"github.com/kujirahand/nadesiko3go/internal/guilib"
	"github.com/webview/webview_go"
)

// bindEditorHandlers は特権ブリッジのうち、文法チェック・自動整形・
// エディタ設定（テーマ・デフォルトフォルダ）・クリップボードのAPIをBindする
// （bindPrivilegedBridge から呼ぶ）。
func bindEditorHandlers(w *webview.Protected, editorMode bool) {
	// Go ↔ JavaScript バインディング: 文法チェック・自動整形（#118）。
	// どちらも実行はせず構文解析だけを行う。
	_ = w.Bind("checkNakoSyntax", func(code, filePath string) string {
		res := checkNakoSyntax(code, filePath, lintModeGonako)
		return marshalJSON(res)
	})
	// 独自HTMLからも呼ばれるので、formatNakoCodeは2引数のまま残し、
	// コロン記法への変換は別名のAPIにする（#120）。
	_ = w.Bind("formatNakoCode", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, false, lintModeGonako)
		return marshalJSON(res)
	})
	_ = w.Bind("formatNakoCodeColon", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, true, lintModeGonako)
		return marshalJSON(res)
	})
	// 実行モードがブラウザ(wnako3)のときは、wnako3の命令一覧で構文解析する（#301）。
	// 既存APIの引数を変えないよう、こちらも別名のAPIにする。
	_ = w.Bind("checkWNakoSyntax", func(code, filePath string) string {
		res := checkNakoSyntax(code, filePath, lintModeWNako)
		return marshalJSON(res)
	})
	// DocTestは文法チェックの応答では始めだけ返し、結果はポーリングで渡す。
	// Bindの中で実行完了を待つと、UIスレッドが止まってエディタが固まる（#516）。
	_ = w.Bind("pollEditorDocTest", func(runID uint64) string {
		status := editorlint.Poll(runID)
		return marshalJSON(status)
	})
	_ = w.Bind("formatWNakoCode", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, false, lintModeWNako)
		return marshalJSON(res)
	})
	_ = w.Bind("formatWNakoCodeColon", func(code, filePath string) string {
		res := formatNakoCode(code, filePath, true, lintModeWNako)
		return marshalJSON(res)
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
			return marshalJSON(map[string]string{
				"folder":    settings.DefaultFolder,
				"effective": getDefaultFolder(),
			})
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
}
