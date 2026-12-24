package main

import (
	"github.com/webview/webview_go"
)

// bindBuildHandlers は特権ブリッジのうち、フォルダの実行ファイル変換と
// Go言語でのビルド（同期版・非同期版・進捗取得）のAPIをBindする
// （bindPrivilegedBridge から呼ぶ）。
func bindBuildHandlers(w *webview.Protected) {
	// 独自HTML向けの同期APIも公開仕様なので、名前・戻り値を維持する。
	_ = w.Bind("buildAppFromFolder", buildAppFromFolderJSON)

	// 重い変換処理はバックグラウンドで実行し、UIからポーリングする (#597)。
	_ = w.Bind("startBuildAppFromFolder", startBuildAppFromFolder)

	// Go ↔ JavaScript バインディング: Go言語でビルド (gogen)
	_ = w.Bind("buildWithGo", buildWithGoJSON)
	_ = w.Bind("startBuildWithGo", startBuildWithGo)

	// Go ↔ JavaScript バインディング: Go言語でビルドのヘルプ本文
	_ = w.Bind("getGoBuildNativeHelp", func() string {
		return goBuildNativeHelp()
	})

	_ = w.Bind("pollBuildJob", func(jobID uint64) string {
		return pollBuildJob(jobID)
	})
}

// 同期・非同期で同一の実行・JSON変換を使う。
func buildAppFromFolderJSON(folderPath, entryPath, outPath, title string) string {
	return marshalJSON(buildAppFromFolder(folderPath, entryPath, outPath, title))
}

func startBuildAppFromFolder(folderPath, entryPath, outPath, title string) uint64 {
	return startBuildJob(func() string {
		return buildAppFromFolderJSON(folderPath, entryPath, outPath, title)
	})
}

func buildWithGoJSON(sourcePath, outPath string, guiApp bool) string {
	return marshalJSON(buildWithGo(sourcePath, outPath, guiApp))
}

func startBuildWithGo(sourcePath, outPath string, guiApp bool) uint64 {
	return startBuildJob(func() string {
		return buildWithGoJSON(sourcePath, outPath, guiApp)
	})
}
