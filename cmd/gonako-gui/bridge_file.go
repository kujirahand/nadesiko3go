package main

import (
	"path/filepath"

	"github.com/webview/webview_go"
)

// bindFileHandlers は特権ブリッジのうち、ファイル一覧・作成・名前変更・削除・
// 読み書き・OSダイアログ・プロジェクト作成と、OSファイラー・ターミナル・
// 外部ブラウザの起動APIをBindする（bindPrivilegedBridge から呼ぶ）。
func bindFileHandlers(w *webview.Protected) {
	// Go ↔ JavaScript バインディング: ファイル一覧取得
	_ = w.Bind("listFiles", func(dirPath string) string {
		listing := listFiles(dirPath)
		return marshalJSON(listing)
	})
	// 次の3つは error キーを空文字列でも常に出す形なので、map のまま返す。
	_ = w.Bind("createNewFile", func(dirPath, name string) string {
		path, err := createNewFile(dirPath, name)
		return marshalJSON(map[string]any{"ok": err == nil, "path": path, "error": errorString(err)})
	})
	_ = w.Bind("renameFile", func(path, name string) string {
		newPath, err := renameFile(path, name)
		return marshalJSON(map[string]any{"ok": err == nil, "path": newPath, "error": errorString(err)})
	})
	_ = w.Bind("deleteFile", func(path string) string {
		err := deleteFile(path)
		return marshalJSON(map[string]any{"ok": err == nil, "error": errorString(err)})
	})
	_ = w.Bind("relativeFilePath", func(base, path string) (string, error) {
		return filepath.Rel(base, path)
	})

	// Go ↔ JavaScript バインディング: ファイル判定と読み込み。
	// バイナリは読み取り専用、Shift_JIS/EUC-JPは確認なしでUTF-8へ変換して返す。
	_ = w.Bind("readFile", func(path string) string {
		res := readEditorFile(path)
		return marshalJSON(res)
	})

	// Go ↔ JavaScript バインディング: ファイル保存
	_ = w.Bind("saveFile", func(path, content, encoding string) string {
		err := writeEditorFile(path, content, encoding)
		return saveFileResultJSON(path, err)
	})

	// Go ↔ JavaScript バインディング: OSファイル選択ダイアログ
	_ = w.Bind("showOpenFileDialog", func(defaultDir string) string {
		path, err := showOpenFileDialog(defaultDir)
		return dialogResultJSON(path, err)
	})

	// Go ↔ JavaScript バインディング: OSファイル保存ダイアログ
	_ = w.Bind("showSaveFileDialog", func(defaultDir, defaultName string) string {
		path, err := showSaveFileDialog(defaultDir, defaultName)
		return dialogResultJSON(path, err)
	})

	// Go ↔ JavaScript バインディング: 新規プロジェクトのメインファイル作成
	_ = w.Bind("createProjectMainFile", func(dirPath string) string {
		fullPath, err := createProjectMainFile(dirPath)
		return pathResultJSON(fullPath, err)
	})

	// Go ↔ JavaScript バインディング: 新規フォルダ作成
	_ = w.Bind("createNewFolder", func(dirPath, name string) string {
		fullPath, err := createNewFolder(dirPath, name)
		return pathResultJSON(fullPath, err)
	})

	// Go ↔ JavaScript バインディング: AI開発用プロジェクト作成
	_ = w.Bind("createAIProject", func(dirPath string) string {
		projectPath, files, err := createAIProject(dirPath)
		return aiProjectResultJSON(projectPath, aiProjectFileNames(files), err)
	})

	// Go ↔ JavaScript バインディング: OSファイラーで表示 (Finder / Explorer)
	_ = w.Bind("revealInFinder", func(targetPath string) string {
		err := revealInFinder(targetPath)
		return okResultJSON(err)
	})

	// Go ↔ JavaScript バインディング: 現在のフォルダでターミナルを開く (#325)
	_ = w.Bind("openTerminal", func(targetPath string) string {
		err := openTerminal(targetPath)
		return okResultJSON(err)
	})

	// Go ↔ JavaScript バインディング: 外部ブラウザでURLを開く（Webマニュアルの詳細リンクなど）
	_ = w.Bind("openExternalURL", func(targetURL string) string {
		err := openExternalURL(targetURL)
		return okResultJSON(err)
	})
}
