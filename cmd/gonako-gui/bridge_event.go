package main

import (
	"os"
	"runtime"

	"github.com/kujirahand/nadesiko3go/internal/guilib"
	"github.com/webview/webview_go"
)

// bindEventInfoHandlers は特権ブリッジのうち、画面部品イベント・タイマーの
// ポンプと、アプリ情報・命令一覧・ひな形一覧の取得APIをBindする
// （bindPrivilegedBridge から呼ぶ）。
func bindEventInfoHandlers(w *webview.Protected, guiRuntime *guiSession, initialFile string) {
	// Go ↔ JavaScript バインディング: 画面部品イベントを実行中のVMへ返す
	// イベント処理も通常実行と同じく非同期。ハンドラ内のダイアログに
	// 画面が応答できるようにするため（#59）、戻り値はポーリング用のIDだけ。
	_ = w.Bind("startNakoEvent", func(runID uint64, handle int, event string, payload guilib.EventPayload) string {
		started := guiRuntime.startEvent(runID, handle, event, payload)
		return marshalJSON(started)
	})

	// Go ↔ JavaScript バインディング: 本体終了後もタイマーを発火させる
	// ポンプ (#528)。イベントと同じく非同期で、戻り値はポーリング用のIDだけ。
	_ = w.Bind("pumpNakoTimers", func(runID uint64) string {
		started := guiRuntime.startPump(runID)
		return marshalJSON(started)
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
		return marshalJSON(info)
	})

	// Go ↔ JavaScript バインディング: 命令一覧取得
	_ = w.Bind("getCommandList", func() string {
		items := getCommandList()
		return marshalJSON(items)
	})

	// Go ↔ JavaScript バインディング: wnako(本家ブラウザ版)の命令一覧取得(#101)
	_ = w.Bind("getWNakoCommandList", func() string {
		items := getWNakoCommandList()
		return marshalJSON(items)
	})

	// Go ↔ JavaScript バインディング: ひな形一覧取得 (cmd/gonako-gui/ui/samples/*.nako3 から自動取得)
	_ = w.Bind("getTemplateList", func() string {
		templates := getTemplateList()
		return marshalJSON(templates)
	})
}
