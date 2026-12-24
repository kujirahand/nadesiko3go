package main

import (
	"github.com/kujirahand/nadesiko3go/cmd/gonako-gui/internal/runcwd"
	"github.com/webview/webview_go"
)

// bindRunHandlers は特権ブリッジのうち、なでしこプログラムの実行・停止・
// 進捗取得・ダイアログ応答のAPIをBindする（bindPrivilegedBridge から呼ぶ）。
func bindRunHandlers(w *webview.Protected, guiRuntime *guiSession, directWindow *directNativeWindowController, initialWorkingDir string) {
	// Go ↔ JavaScript バインディング: 独自HTMLから使う従来の実行API
	_ = w.Bind("runNakoCode", func(code string) string {
		result := guiRuntime.run(runRequest{code: code, filename: "gui.nako3", windows: directWindow})
		return marshalJSON(result)
	})
	_ = w.Bind("startNakoCode", func(code string) uint64 {
		return guiRuntime.start(runRequest{code: code, filename: "gui.nako3"})
	})

	// 実行中のプログラムへ停止を要求する (#590)
	_ = w.Bind("stopNakoRun", func(runID uint64) bool {
		return guiRuntime.stopRun(runID)
	})

	// 内蔵エディタ用。ファイル位置とウィンドウ表示モードも受け取る。
	// CWDはプロセス全体で共有されるため、ここではos.Chdirしない。決めた
	// 作業ディレクトリをrunRequest.workDirでrunへ渡し、移動と復元はexecMuで
	// 直列化した内側（実行中）で行う。
	// 相対パスの絶対化は呼び出し時点のプロセスCWDを使い、実行中のCWD変更とは同期しない。
	_ = w.Bind("runNakoFile", func(code string, filePath string, windowMode bool) string {
		result := guiRuntime.run(editorRunRequest(code, filePath, initialWorkingDir, windowMode))
		return marshalJSON(result)
	})

	// ダイアログを使うプログラムはWebViewのUIスレッドを塞がないよう、
	// バックグラウンドで実行してHTML側から進捗を取得する。
	// CWDはプロセス全体で共有されるため、ここではos.Chdirせず、決めた
	// 作業ディレクトリをrunRequest.workDirでstartへ渡す。実際の移動と復元は実行
	// goroutine側がexecMuで直列化した内側で行う。
	// 相対パスの絶対化は呼び出し時点のプロセスCWDを使い、実行中のCWD変更とは同期しない。
	_ = w.Bind("startNakoFile", func(code string, filePath string, windowMode bool) uint64 {
		return guiRuntime.start(editorRunRequest(code, filePath, initialWorkingDir, windowMode))
	})

	// 「ウィンドウ(GUI)」実行モード。エディタとは別プロセス・別ウィンドウで
	// プログラムを動かす（#97）。これにより『母艦のウィンドウ変更』は
	// 新しいウィンドウ自身に効き、エディタのウィンドウには影響しない。
	_ = w.Bind("runNakoInNewWindow", func(code string, filePath string) string {
		result := launchNakoWindowProcess(code, filePath)
		return marshalJSON(result)
	})

	// 「ブラウザ(wnako3)」実行モード。別プロセス・別ウィンドウで、
	// プログラムをブラウザ版なでしこ（タートル付き）として動かす（#63）。
	_ = w.Bind("runNakoInWNako3", func(code string, filePath string) string {
		result := launchWNako3WindowProcess(code, filePath)
		return marshalJSON(result)
	})

	_ = w.Bind("pollNakoRun", func(runID uint64) string {
		status := guiRuntime.poll(runID)
		return marshalJSON(status)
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
}

// editorRunRequest は同期・非同期実行に共通の実行場所と取り込み起点を設定する。
// 「母艦」はエディタ内蔵実行でエディタ自身を動かさない疑似コントローラー
// を使う（#97）。保存前は専用の目印で相対取り込みを制限する（#542）。
func editorRunRequest(code, filePath, initialWorkingDir string, windowMode bool) runRequest {
	runFile, workDir := runcwd.NakoRunLocation(filePath, initialWorkingDir)
	return runRequest{
		code:       code,
		filename:   runFile,
		sourcePath: unsavedSourcePath(filePath == ""),
		windowMode: windowMode,
		windows:    newVirtualWindowController(),
		workDir:    workDir,
	}
}
