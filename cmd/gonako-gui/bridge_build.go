package main

import (
	"github.com/webview/webview_go"
)

// bindBuildHandlers は特権ブリッジのうち、フォルダの実行ファイル変換と
// Go言語でのビルド（同期版・非同期版・進捗取得）のAPIをBindする
// （bindPrivilegedBridge から呼ぶ）。
func bindBuildHandlers(w *webview.Protected) {
	// Go ↔ JavaScript バインディング: フォルダを実行ファイルに変換
	_ = w.Bind("buildAppFromFolder", func(folderPath, entryPath, outPath, title string) string {
		res := buildAppFromFolder(folderPath, entryPath, outPath, title)
		return marshalJSON(res)
	})

	// 重い変換処理はバックグラウンドで実行し、UIからポーリングする (#597)。
	_ = w.Bind("startBuildAppFromFolder", func(folderPath, entryPath, outPath, title string) uint64 {
		return startBuildJob(func() string {
			res := buildAppFromFolder(folderPath, entryPath, outPath, title)
			return marshalJSON(res)
		})
	})

	// Go ↔ JavaScript バインディング: Go言語でビルド (gogen)
	_ = w.Bind("buildWithGo", func(sourcePath, outPath string, guiApp bool) string {
		res := buildWithGo(sourcePath, outPath, guiApp)
		return marshalJSON(res)
	})

	_ = w.Bind("startBuildWithGo", func(sourcePath, outPath string, guiApp bool) uint64 {
		return startBuildJob(func() string {
			res := buildWithGo(sourcePath, outPath, guiApp)
			return marshalJSON(res)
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
