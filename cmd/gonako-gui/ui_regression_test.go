package main

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func readUIAsset(t *testing.T, name string) string {
	t.Helper()
	b, err := uiFS.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEditorUsesClipboardBridgeWithoutBrowserClipboard(t *testing.T) {
	app := readUIAsset(t, "app.js")
	if strings.Contains(app, "navigator.clipboard.readText") {
		t.Fatal("app.js must not manually paste clipboard text in addition to the WebView default action")
	}
	for _, required := range []string{
		"isCmdOrCtrl && isInput",
		"window.readClipboardText()",
		"window.writeClipboardText(selectedText)",
		"activeEl.setRangeText",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing input clipboard bridge %q", required)
		}
	}
}

func TestEditorDefaultFolderUIIsWired(t *testing.T) {
	if html := readUIAsset(t, "index.html"); !strings.Contains(html, "menu-item-default-folder") ||
		!strings.Contains(html, "プロジェクトパスを変更") {
		t.Fatal("index.html にプロジェクトパス変更のメニュー項目がありません")
	}
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"getEditorDefaultFolder",
		"setEditorDefaultFolder",
		"chooseEditorDefaultFolder",
		"info.defaultDir",
		"任意フォルダを指定",
		"ドキュメントを指定",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js に %q がありません", required)
		}
	}
	for _, removed := range []string{
		"フォルダーを選ぶ",
		"ドキュメントフォルダーに戻す",
		"default-folder-close",
	} {
		if strings.Contains(app, removed) {
			t.Fatalf("app.js に旧ダイアログ表記 %q が残っています", removed)
		}
	}
}

func TestHighlightScrollUsesUnclampedTransform(t *testing.T) {
	highlight := readUIAsset(t, "editor-highlight.js")
	if !strings.Contains(highlight, "layer.style.transform") {
		t.Fatal("editor-highlight.js must move the highlight layer by the textarea scroll offset")
	}
	for _, oldAssignment := range []string{"layer.scrollTop =", "layer.scrollLeft ="} {
		if strings.Contains(highlight, oldAssignment) {
			t.Fatalf("editor-highlight.js must not use clamped overlay scrolling: found %q", oldAssignment)
		}
	}

	style := readUIAsset(t, "style.css")
	if !strings.Contains(style, "overflow: visible;") {
		t.Fatal("the transformed highlight layer must remain visible inside the clipping editor host")
	}
}

func TestGUIEventBridgeIsWired(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"window.runNakoFile(code, currentFilePath || '', isWindowMode)",
		"window.startNakoEvent(",
		"collectGUIValues()",
		"applyGUIOperations(status.operations)",
		// イベント中のダイアログに応答できること（#59）。
		"window.resolveNakoDialog(eventRunID",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing GUI bridge contract %q", required)
		}
	}
}

// イベントのpayloadは { values: {ハンドル: {value, checked?}}, dropFiles } の形で送る (#355)。
// checkbox・radioの選択状態を送ること、dropのファイルを専用フィールドで渡すこと、
// Goから届くcheckedの操作を画面へ反映することを、エディタと梱包アプリの両方で確かめる。
func TestGUIEventPayloadCarriesCheckedAndDropFiles(t *testing.T) {
	for _, asset := range []string{"app.js", "bundled/app.js"} {
		source := readUIAsset(t, asset)
		for _, required := range []string{
			"{ value: ",
			`input[type="checkbox"], input[type="radio"]`,
			".checked = ",
			"values: ",
			"dropFiles:",
			"'checked'",
		} {
			if !strings.Contains(source, required) {
				t.Fatalf("%s is missing event payload contract %q", asset, required)
			}
		}
		if strings.Contains(source, "__gonako_drop_files") {
			t.Fatalf("%s still uses the retired __gonako_drop_files key", asset)
		}
	}
}

// TestGUIEventPayloadCarriesMouseInfo は、マウスイベントの座標・ボタン・ホイール値が
// 両アセットから届くことを確かめる。座標は登録先要素基準 (#657)。
func TestGUIEventPayloadCarriesMouseInfo(t *testing.T) {
	for _, asset := range []string{"app.js", "bundled/app.js"} {
		source := readUIAsset(t, asset)
		for _, required := range []string{
			"mouseX:",
			"getBoundingClientRect",
			"mouseButton:",
			"wheelDelta:",
			"'contextmenu'",
			"preventDefault",
		} {
			if !strings.Contains(source, required) {
				t.Fatalf("%s is missing mouse payload contract %q", asset, required)
			}
		}
		if !regexp.MustCompile(`=== 'contextmenu'\)\s*\w+\.preventDefault\(\)`).MatchString(source) {
			t.Fatalf("%s does not preventDefault on contextmenu", asset)
		}
	}
}

// TestGUIValuesRegressionRunsInNode は、文字列の有無ではなく実物の収集・反映
// 関数を Node で実行して確かめる (Issue #355 の受け入れ条件: エディタと
// 梱包アプリの両方で checked が伝わること)。
func TestGUIValuesRegressionRunsInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("JavaScriptの確認にはNode.jsが必要です")
	}
	cmd := exec.Command(node, "testdata/gui-values-regression.cjs")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("GUIの値収集と checked 反映: %v\n%s", err, output)
	}
}

// TestDOMSyncRegressionRunsInNode は、text/html 操作で旧子孫の要素キャッシュが
// 消えることを両画面の実物の apply 関数で確かめる (Issue #353)。
func TestDOMSyncRegressionRunsInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("JavaScriptの確認にはNode.jsが必要です")
	}
	cmd := exec.Command(node, "testdata/dom-sync-regression.cjs")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("text/html 操作後の要素キャッシュ: %v\n%s", err, output)
	}
}

func TestGUIOperationBridgeSupportsPartAttributesAndSelectReplacement(t *testing.T) {
	for _, asset := range []string{"app.js", "bundled/app.js"} {
		source := readUIAsset(t, asset)
		for _, required := range []string{".attributes || {}", ".styles || {}", "replaceChildren()"} {
			if !strings.Contains(source, required) {
				t.Fatalf("%s is missing GUI part operation support %q", asset, required)
			}
		}
	}
}

func TestFileDialogCommandsInsertStringLiterals(t *testing.T) {
	want := map[string]string{
		"ファイル選択":   "『S』のファイル選択",
		"保存ファイル選択": "『S』の保存ファイル選択",
		"フォルダ選択":   "『S』のフォルダ選択",
	}
	for _, command := range getCommandList() {
		expected, ok := want[command.Name]
		if !ok {
			continue
		}
		if command.Template != expected {
			t.Errorf("%s template = %q, want %q", command.Name, command.Template, expected)
		}
		delete(want, command.Name)
	}
	for name := range want {
		t.Errorf("command list does not contain %s", name)
	}
}

func TestCommandGroupsCollapseUnlessSearching(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"const expandedCmdGroups = new Set()",
		"const collapsed = !isSearching && !expandedCmdGroups.has(groupName)",
		"if (isSearching) return",
		"if (mode === 'group') expandedCmdGroups.clear()",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing grouped-search behavior %q", required)
		}
	}
}

func TestFileTabLoadsDirectoryOnFirstOpen(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"let hasLoadedFileList = false",
		"let isLoadingFileList = false",
		"if (!hasLoadedFileList && !isLoadingFileList)",
		"loadDirectory(defaultDirPath || desktopDirPath || homeDirPath || '$DESKTOP')",
		"hasLoadedFileList = true",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing first file-tab load behavior %q", required)
		}
	}
}

func TestFileTabNavigationControls(t *testing.T) {
	html := readUIAsset(t, "index.html")
	for _, required := range []string{
		`id="btn-file-refresh"`,
		`id="btn-file-up"`,
		`id="btn-open-folder"`,
		`id="btn-new-folder"`,
		`id="btn-new-file"`,
		`id="btn-open-terminal"`,
	} {
		if !strings.Contains(html, required) {
			t.Fatalf("index.html is missing file navigation control %q", required)
		}
	}
	for _, removed := range []string{`id="btn-file-home"`} {
		if strings.Contains(html, removed) {
			t.Fatalf("index.html still contains removed file control %q", removed)
		}
	}

	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"window.revealInFinder(folderPath)",
		"window.openTerminal(folderPath)",
		"window.createNewFolder(",
		"await loadDirectory(pathDirName(data.path))",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing file navigation behavior %q", required)
		}
	}
	if strings.Contains(app, "window.showFolderDialog(") {
		t.Fatal("folder open button must reveal the current folder instead of showing a selection dialog")
	}
}

// ファイル操作は画面下部の大きなボタンではなく、タブ直下の小さな
// アイコンのみの1行バーに置き、その右端にターミナル起動を置くこと (#325)。
func TestFileTabActionsAreCompactIconBarBelowTabs(t *testing.T) {
	html := readUIAsset(t, "index.html")

	// 旧来の下部フッターは残さない
	for _, removed := range []string{"file-footer-bar", "btn-file-footer", "📂 フォルダ開く", "📄 新規ファイル", "📁 新規フォルダ"} {
		if strings.Contains(html, removed) {
			t.Fatalf("index.html still contains the old file footer %q", removed)
		}
	}

	// 操作バーがファイルタブ内、ファイル一覧より前（タブ直下側）にあること
	barIdx := strings.Index(html, `class="file-action-bar"`)
	listIdx := strings.Index(html, `id="file-list"`)
	if barIdx < 0 || listIdx < 0 || barIdx > listIdx {
		t.Fatal("file action bar must be inside the file tab above the file list")
	}

	// アイコンだけのボタンが1行に並び、ターミナルが新規フォルダの右側にあること
	bar := html[barIdx:listIdx]
	prev := -1
	for _, id := range []string{`id="btn-open-folder"`, `id="btn-new-file"`, `id="btn-new-folder"`, `id="btn-open-terminal"`} {
		idx := strings.Index(bar, id)
		if idx < 0 {
			t.Fatalf("file action bar is missing %q", id)
		}
		if idx < prev {
			t.Fatalf("file action bar buttons are out of order at %q", id)
		}
		prev = idx
	}
	for _, required := range []string{`class="btn-file-action"`, `aria-label="ターミナルを開く"`, `title="現在のフォルダでターミナルを開く"`} {
		if !strings.Contains(bar, required) {
			t.Fatalf("file action bar is missing %q", required)
		}
	}

	style := readUIAsset(t, "style.css")
	for _, required := range []string{".file-action-bar {", "flex-wrap: nowrap;", ".btn-file-action {", "width: 28px;", ".btn-open-terminal {", "margin-left: auto;"} {
		if !strings.Contains(style, required) {
			t.Fatalf("style.css is missing compact file action style %q", required)
		}
	}
	for _, removed := range []string{".file-footer-bar", ".btn-file-footer"} {
		if strings.Contains(style, removed) {
			t.Fatalf("style.css still contains the old file footer style %q", removed)
		}
	}

	bridgeSrc := readBridgeSources(t)
	if !strings.Contains(bridgeSrc, `w.Bind("openTerminal"`) {
		t.Fatal("特権ブリッジに openTerminal のBindがありません")
	}
}

// readBridgeSources は特権ブリッジ（main.go の bindPrivilegedBridge 以降と、
// そこから呼ぶ bridge_*.go）のソースを連結して返す。
func readBridgeSources(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	mainSrc := string(src)
	start := strings.Index(mainSrc, "func bindPrivilegedBridge(")
	if start < 0 {
		t.Fatal("main.go に func bindPrivilegedBridge() がありません")
	}
	var b strings.Builder
	b.WriteString(mainSrc[start:])
	for _, file := range []string{"bridge_run.go", "bridge_editor.go", "bridge_event.go", "bridge_file.go", "bridge_build.go"} {
		part, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString("\n")
		b.Write(part)
	}
	return b.String()
}

func TestNewButtonOffersFileOrProjectChoice(t *testing.T) {
	html := readUIAsset(t, "index.html")
	for _, required := range []string{
		`id="btn-new"`,
		`id="new-menu"`,
		`id="menu-item-new-file"`,
		`id="menu-item-new-project"`,
	} {
		if !strings.Contains(html, required) {
			t.Fatalf("index.html is missing new-menu control %q", required)
		}
	}

	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"toggleNewMenu()",
		"menuItemNewFile.addEventListener('click', newFile)",
		"menuItemNewProject.addEventListener('click', newProject)",
		"window.createNewFolder(",
		"window.createAIProject(data.path)",
		"window.createProjectMainFile(data.path)",
		"'main.nako3'",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing new-menu behavior %q", required)
		}
	}
	if strings.Contains(app, "btnNew.addEventListener('click', newFile)") {
		t.Fatal("btn-new must open the new-file/new-project picker instead of creating a file directly")
	}
}

func TestNewFolderAutomaticallyScaffoldsAIProject(t *testing.T) {
	app := readUIAsset(t, "app.js")
	newFolderStart := strings.Index(app, "btnNewFolder.addEventListener")
	if newFolderStart < 0 {
		t.Fatal("app.js is missing the new-folder button handler")
	}
	newFolderEnd := strings.Index(app[newFolderStart:], "\n  });")
	if newFolderEnd < 0 {
		t.Fatal("could not find the end of the new-folder button handler")
	}
	handler := app[newFolderStart : newFolderStart+newFolderEnd]

	for _, required := range []string{
		"window.createAIProject(data.path)",
	} {
		if !strings.Contains(handler, required) {
			t.Fatalf("new-folder handler is missing automatic AI project scaffolding %q", required)
		}
	}
}

func TestNewProjectUsesDocumentsFolder(t *testing.T) {
	app := readUIAsset(t, "app.js")
	start := strings.Index(app, "async function newProject()")
	if start < 0 {
		t.Fatal("新規プロジェクト処理がありません")
	}
	end := strings.Index(app[start:], "if (menuItemNewFile)")
	if end < 0 {
		t.Fatal("新規プロジェクト処理がありません")
	}
	handler := app[start : start+end]
	if !strings.Contains(handler, "'$DOCUMENTS', name") {
		t.Fatal("ドキュメントフォルダが指定されていません")
	}
}

func TestAIProjectTemplateMenuIsWired(t *testing.T) {
	html := readUIAsset(t, "index.html")
	for _, required := range []string{`id="menu-item-ai-project"`, "AI用の雛形を作成"} {
		if !strings.Contains(html, required) {
			t.Fatalf("index.html is missing AI project menu %q", required)
		}
	}

	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"(currentFilePath ? pathDirName(currentFilePath) : '') || currentDirPath",
		"showConfirmDialog(",
		"既存のファイルは上書きしません",
		"window.createAIProject(targetDir)",
		"activateTab(tabBtnFile, tabContentFile)",
		"await loadDirectory(data.path)",
		"AGENTS.md",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing AI project behavior %q", required)
		}
	}
}

func TestOutputPanelCanCloseAndReopensOnRun(t *testing.T) {
	html := readUIAsset(t, "index.html")
	if !strings.Contains(html, `id="btn-close-output"`) {
		t.Fatal("index.html is missing the output panel close button")
	}

	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"function setOutputPanelOpen(open)",
		"btnCloseOutput.addEventListener('click', () => setOutputPanelOpen(false))",
		"async function runCode() {\n    setOutputPanelOpen(true)",
		"splitterH.classList.toggle('is-closed', !open)",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing output panel behavior %q", required)
		}
	}
}

// ウィンドウモードでは『表示』は画面プレビューに描かれる。同じ文字を下の
// 出力欄にも流すと二重に見えるので、出力欄はコマンドラインのときだけ使う。
func TestWindowModeDoesNotDuplicateDisplayOutput(t *testing.T) {
	app := readUIAsset(t, "app.js")
	if !strings.Contains(app, "if (!isWindowMode) appendGUIOutput(status.output") {
		t.Fatal("ウィンドウモードでは『表示』の出力を出力欄へ流してはいけない（画面プレビューと二重になる）")
	}
	if strings.Contains(app, "appendGUIOutput(data.output") {
		t.Fatal("実行結果・イベント結果の出力を出力欄へ流すと、画面プレビューと二重になる")
	}
}

// バイナリは確認ダイアログを出さずに読み取り専用で開き、
// Shift_JIS/EUC-JPは確認なしでUTF-8へ変換して開く（#44）。
func TestBinaryFileOpensReadOnlyWithoutConfirmation(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"window.readFile(filePath)",
		"isBinaryFile = !!data.isBinary",
		"editor.readOnly = isBinaryFile",
		"data.encoding === 'Shift_JIS' || data.encoding === 'EUC-JP' ? data.encoding : 'UTF-8'",
		"window.saveFile(targetPath, contentToSave, currentFileEncoding)",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing binary/encoding handling %q", required)
		}
	}
	for _, forbidden := range []string{
		"showBinaryOpenConfirmDialog",
		"window.readFile(filePath, true)",
	} {
		if strings.Contains(app, forbidden) {
			t.Fatalf("app.js must not ask for confirmation any more: %q", forbidden)
		}
	}
}

func TestFileItemsUseContextMenuWithoutMoreButton(t *testing.T) {
	app := readUIAsset(t, "app.js")
	if strings.Contains(app, "item-more-btn") {
		t.Fatal("file items must not include a more button")
	}
	if !strings.Contains(app, "item.addEventListener('contextmenu'") {
		t.Fatal("file items must retain the context menu")
	}

	style := readUIAsset(t, "style.css")
	if strings.Contains(style, ".item-more-btn") {
		t.Fatal("style.css still contains unused more button styles")
	}
}

func TestDOMHTMLAndFocusOperationsAreApplied(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"op.type === 'html'",
		"el.innerHTML = op.html || ''",
		"op.type === 'focus'",
		"el.focus()",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing DOM operation %q", required)
		}
	}
}

func TestDOMLifecycleOperationsAreApplied(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"const guiElements = new Map()",
		"guiElements.set(Number(op.handle), el)",
		"if (!op.detached)",
		"op.type === 'append'",
		"parent.appendChild(el)",
		"op.type === 'remove'",
		"guiElements.delete(handle)",
		"el.remove()",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing DOM lifecycle operation %q", required)
		}
	}
}

// 重い変換処理は、同期バインディングではなくバックグラウンドジョブ＋
// 進捗ダイアログで実行すること (#597)。同期で呼ぶと完了まで画面が
// 固まってしまう。
func TestBuildUsesProgressDialog(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"function showProgressDialog(title, message)",
		"async function runBuildJob(startFn)",
		"window.startBuildWithGo(currentFilePath, outPath, gui)",
		"window.startBuildAppFromFolder(folder, currentFilePath, outPath, title)",
		"window.pollBuildJob(jobID)",
		"しばらくお待ちください",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing build progress handling %q", required)
		}
	}
	index := readUIAsset(t, "index.html")
	if !strings.Contains(index, `id="dialog-progress-wrapper"`) {
		t.Fatal("index.html is missing dialog-progress-wrapper")
	}
}

func TestPromptDialogIgnoresIMEEnter(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"dialogInput.addEventListener('compositionstart'",
		"dialogInput.addEventListener('compositionend'",
		"event.isComposing || dialogInputIMEComposing || event.keyCode === 229",
		"if (isDialogIMEKeyEvent(e)) return;",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing IME dialog guard %q", required)
		}
	}
	// 入力欄を持つダイアログの数だけガードが要る (Prompt / GoBuild (#426) など)。
	if got := strings.Count(app, "if (isDialogIMEKeyEvent(e)) return;"); got != 4 {
		t.Fatalf("IME dialog guard count = %d, want 4", got)
	}
}

// 文法チェックは、DocTestがあれば続けて実行し、結果をポーリングで受け取ること（#516）。
func TestSyntaxCheckRunsDocTest(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"DocTestが含まれ、文法エラーが無いときだけサンプルを実行する（#516）。",
		"window.pollEditorDocTest",
		"discardEditorDocTest",
		"DocTestを実行しています",
		"DocTestで失敗があります",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js にDocTestつき文法チェックの処理 %q がありません", required)
		}
	}
	html := readUIAsset(t, "index.html")
	if !strings.Contains(html, "DocTestがあれば続けて実行します") {
		t.Fatal("文法チェックボタンの説明がDocTestに更新されていません")
	}
}

// 文法チェックと自動整形が実行モードの命令セットで行われること（#301）。
func TestSyntaxCheckFollowsRunMode(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"return selectAppType.value === 'wnako3';",
		"const checker = isWNakoRunMode() ? window.checkWNakoSyntax : window.checkNakoSyntax;",
		"(colon ? window.formatWNakoCodeColon : window.formatWNakoCode)",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js に実行モード別の文法チェック処理 %q がありません", required)
		}
	}
}

// 実行モードに合わせて命令一覧が切り替わり、表示順ボタンと配色が揃うこと（#124）。
func TestRunModeSynchronizesCommandListSource(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"selectAppType.addEventListener('change', () =>",
		"setCmdSource(mode === 'wnako3' ? 'wnako' : 'gonako')",
		"async function setCmdSource(source)",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js に実行モードと命令一覧の同期処理 %q がありません", required)
		}
	}

	html := readUIAsset(t, "index.html")
	if strings.Contains(html, `id="cmd-source-gonako"`) || strings.Contains(html, `id="cmd-source-wnako"`) {
		t.Fatal("命令一覧の手動切り替えボタンが残っています")
	}
}

// wnakoの命令一覧が同梱され、マニュアルへのリンクが付くこと（#101）。
func TestWNakoCommandListIsEmbedded(t *testing.T) {
	items := getWNakoCommandList()
	if len(items) < 500 {
		t.Fatalf("wnakoの命令一覧が少なすぎます: %d件", len(items))
	}
	for _, item := range items {
		if item.Name != "表示" {
			continue
		}
		if item.DocURL == "" {
			t.Fatal("『表示』のマニュアルURLがありません")
		}
		if item.Template != "【S】を表示" {
			t.Fatalf("『表示』の書式が違います: %q", item.Template)
		}
		return
	}
	t.Fatal("wnakoの命令一覧に『表示』がありません")
}

// gonakoの命令一覧にもマニュアル(Web)へのリンクが付くこと。
func TestGonakoCommandListHasDocURL(t *testing.T) {
	items := getCommandList()
	if len(items) < 100 {
		t.Fatalf("gonakoの命令一覧が少なすぎます: %d件", len(items))
	}
	checked := 0
	for _, item := range items {
		if item.DocURL == "" {
			t.Fatalf("『%s』のマニュアルURLがありません", item.Name)
		}
		if !strings.HasPrefix(item.DocURL, "https://nadesi.com/v3/doc/index.php?") {
			t.Fatalf("『%s』のマニュアルURLが不正です: %s", item.Name, item.DocURL)
		}
		if item.Name == "表示" {
			if !strings.Contains(item.DocURL, "plugin_system%2F") {
				t.Fatalf("『表示』のマニュアルURLにplugin_systemがありません: %s", item.DocURL)
			}
			checked++
		}
		if item.Name == "画像新規作成" {
			if !strings.Contains(item.DocURL, "gonako%2F") {
				t.Fatalf("『画像新規作成』のマニュアルURLにgonakoがありません: %s", item.DocURL)
			}
			checked++
		}
	}
	if checked < 2 {
		t.Fatal("代表的な命令（表示、画像新規作成）が検証されませんでした")
	}

	// wnakoの命令一覧も{プラグイン名}%2F{命令名}形式のURLを持つこと
	wnakoItems := getWNakoCommandList()
	for _, item := range wnakoItems {
		if item.Name == "AJAX_JSON取得" {
			if !strings.Contains(item.DocURL, "plugin_browser%2F") {
				t.Fatalf("wnakoの『AJAX_JSON取得』のマニュアルURLが不正です: %s", item.DocURL)
			}
		}
	}

	app := readUIAsset(t, "app.js")

	// 命令クリック時はHTMLカードを即座に表示し、右上のリンクから外部ブラウザの
	// Webマニュアルへ誘導する。ソースURLは短いファイル名ラベルのリンクにする。
	for _, required := range []string{"function displayCommandHelp(", "help-card", "createHelpField("} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js にHTML形式の命令ヘルプ表示がありません: %q", required)
		}
	}
	if !strings.Contains(app, "→Webマニュアル") {
		t.Fatal("app.js に外部ブラウザへのマニュアルリンクがありません")
	}
	if !strings.Contains(app, "function openExternalLink(") {
		t.Fatal("app.js に外部ブラウザでリンクを開く openExternalLink がありません")
	}
	for _, required := range []string{"const sourceName = cmd.file", "createExternalHelpLink(cmd.url, sourceName, 'help-source-link')"} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js がソースURLを短いラベルのリンクとして表示していません: %q", required)
		}
	}
	if !strings.Contains(app, "window.openExternalURL") {
		t.Fatal("app.js が Go側の openExternalURL バインディングを呼んでいません")
	}
	for _, required := range []string{"JSON.parse(rawResult)", "result.ok !== true", "外部ブラウザを開けませんでした"} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js が外部ブラウザ起動失敗を処理していません: %q", required)
		}
	}

	html := readUIAsset(t, "index.html")
	if !strings.Contains(html, `<div id="output" class="output">`) {
		t.Fatal("index.html の出力領域がHTMLヘルプを表示できるコンテナではありません")
	}
	style := readUIAsset(t, "style.css")
	for _, required := range []string{".output.has-command-help", ".help-web-link", "position: sticky", ".help-card", ".help-source-link"} {
		if !strings.Contains(style, required) {
			t.Fatalf("style.css に命令ヘルプの表示スタイルがありません: %q", required)
		}
	}

	// Go側にも外部ブラウザでURLを開くバインディングがあること
	mainSrc, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readBridgeSources(t), `w.Bind("openExternalURL"`) {
		t.Fatal("特権ブリッジに openExternalURL のBindがありません")
	}
	for _, required := range []string{"return runExternalLauncher(cmd)", "return cmd.Run()"} {
		if !strings.Contains(string(mainSrc), required) {
			t.Fatalf("main.go が外部ブラウザの終了結果を処理していません: %q", required)
		}
	}
}

// ランチャーが起動後に非ゼロ終了した場合、その失敗を呼び出し元へ返すこと。
func TestRunExternalLauncherReportsExitFailure(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=TestExternalLauncherHelperProcess")
	cmd.Env = append(os.Environ(), "GO_WANT_EXTERNAL_LAUNCHER_HELPER=1")
	if err := runExternalLauncher(cmd); err == nil {
		t.Fatal("ランチャーの非ゼロ終了が成功として扱われました")
	}
}

func TestExternalLauncherHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_EXTERNAL_LAUNCHER_HELPER") != "1" {
		return
	}
	os.Exit(7)
}

// ライトモード (#112): 配色はCSS変数に集約し、data-gonako-themeで切り替える。
func TestEditorSupportsLightTheme(t *testing.T) {
	style := readUIAsset(t, "style.css")
	if !strings.Contains(style, `:root[data-gonako-theme="light"]`) {
		t.Fatal("style.css must define the light theme palette")
	}
	for _, hardcoded := range []string{"#585b70", "#6c7086", "#7f849c", "#f5c2e7", "rgba(255, 255, 255, 0.08)"} {
		if strings.Count(style, hardcoded) != 1 {
			t.Fatalf("style.css should only use %q in the dark palette variables", hardcoded)
		}
	}
	html := readUIAsset(t, "index.html")
	app := readUIAsset(t, "app.js")
	if !strings.Contains(html, `id="menu-item-theme"`) {
		t.Fatal("index.html is missing the theme menu item")
	}
	for _, required := range []string{"window.getEditorTheme()", "window.setEditorTheme(next)"} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing theme bridge %q", required)
		}
	}
	for _, page := range []string{"bundled/app.css", "bundled/text.html", "wnako3run.html"} {
		if !strings.Contains(readUIAsset(t, page), "data-gonako-theme") {
			t.Fatalf("%s must follow data-gonako-theme", page)
		}
	}
}

func TestThemeScript(t *testing.T) {
	for theme, want := range map[string]string{"ライト": `("light")`, "ダーク": `("dark")`, "自動": `("auto")`} {
		script := themeScript(theme)
		if !strings.HasSuffix(script, want+";") || !strings.Contains(script, "data-gonako-theme") {
			t.Fatalf("themeScript(%s) is wrong: %s", theme, script)
		}
	}
}

// Issue #200: 保存要求時にエディタ内容をキャプチャし、応答待ち中の再編集と区別する。
// savedContentには実際に保存した内容だけを入れる（応答後にeditor.valueを再読み込みしない）。
func TestSaveCapturesContentBeforeAwait(t *testing.T) {
	app := readUIAsset(t, "app.js")
	// doSaveToPath関数内で、保存前にエディタ内容をキャプチャしていること
	for _, required := range []string{
		"const contentToSave = editor.value",
		"window.saveFile(targetPath, contentToSave, currentFileEncoding)",
		"savedContent = contentToSave",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js is missing save content capture %q", required)
		}
	}
	// 保存成功時にeditor.valueを直接読んでいないこと（応答待ち中の再編集と混同しないため）
	saveFuncStart := strings.Index(app, "async function doSaveToPath(targetPath)")
	if saveFuncStart < 0 {
		t.Fatal("app.js is missing doSaveToPath function")
	}
	saveFuncEnd := strings.Index(app[saveFuncStart:], "\n  }")
	if saveFuncEnd < 0 {
		t.Fatal("could not find the end of doSaveToPath function")
	}
	saveFunc := app[saveFuncStart : saveFuncStart+saveFuncEnd]
	// savedContentへの代入がcontentToSaveからであることを確認
	if strings.Contains(saveFunc, "savedContent = editor.value") {
		t.Fatal("doSaveToPath must not read editor.value after await for savedContent (use captured contentToSave)")
	}
}

// Issue #183: -url で外部ページを開くときは特権ブリッジ（ファイル操作・
// コード実行などのBind）を登録しない。Bindはページ遷移先にもJS shimを
// 注入するため、targetURL=="" の内部UI限定にする。
func TestPrivilegedBridgeBoundOnlyForInternalUI(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	mainSrc := string(src)

	// main() 本体に特権Bindを直接登録しない（bindPrivilegedBridgeへ集約）
	mainStart := strings.Index(mainSrc, "func main() {")
	mainEnd := strings.Index(mainSrc, "func bindPrivilegedBridge(")
	if mainStart < 0 || mainEnd < 0 || mainEnd < mainStart {
		t.Fatal("main.go に func main() / func bindPrivilegedBridge() がありません")
	}
	mainBody := mainSrc[mainStart:mainEnd]
	if strings.Contains(mainBody, "w.Bind(") {
		t.Fatal("main() が特権ブリッジのBindを直接登録しています")
	}
	// bindPrivilegedBridge の呼び出しは targetURL=="" の内部UIに限定する
	call := "if targetURL == \"\" {\n\t\tbindPrivilegedBridge("
	if !strings.Contains(mainBody, call) {
		t.Fatal("main() が targetURL==\"\" のときだけ bindPrivilegedBridge を呼んでいません")
	}
	if strings.Count(mainBody, "bindPrivilegedBridge(") != 1 {
		t.Fatal("bindPrivilegedBridge の呼び出しが1箇所ではありません")
	}

	// ファイル操作・コード実行の特権Bindが専用関数（とそこから呼ぶ bridge_*.go）の中にあること
	bridge := readBridgeSources(t)
	for _, name := range []string{
		`w.Bind("runNakoCode"`, `w.Bind("runNakoFile"`, `w.Bind("readFile"`,
		`w.Bind("saveFile"`, `w.Bind("listFiles"`, `w.Bind("createNewFile"`,
		`w.Bind("renameFile"`, `w.Bind("deleteFile"`, `w.Bind("showSaveFileDialog"`,
		`w.Bind("relativeFilePath"`,
		`w.Bind("openExternalURL"`,
		`w.Bind("openTerminal"`,
	} {
		if !strings.Contains(bridge, name) {
			t.Fatalf("bindPrivilegedBridge に %s がありません", name)
		}
	}
}

// #354: コンテキストメニューの「保存して開く」で、保存待ち中にメニューが
// 閉じても操作開始時に選んだファイルを開けることを確認する。
// 製品 app.js の対象範囲を Node.js で DOM スタブ実行して検証する。
func TestContextMenuOpenEditorKeepsTargetAcrossSave(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("JavaScriptの確認にはNode.jsが必要です")
	}
	cmd := exec.Command(node, "testdata/context-menu-regression.cjs")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("コンテキストメニューの回帰テストに失敗しました: %v\n%s", err, output)
	}
}

// ひな形がジャンルと実行モードで絞り込めること（#445）。
func TestTemplateFiltersByGenreAndRunMode(t *testing.T) {
	index := readUIAsset(t, "index.html")
	for _, required := range []string{
		`id="template-mode-note"`,
		`id="template-genre-filters"`,
		`id="template-show-all"`,
	} {
		if !strings.Contains(index, required) {
			t.Fatalf("index.html にひな形の絞り込み要素 %q がありません", required)
		}
	}

	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"const templateGenres = [",
		"function renderTemplateGenreFilters()",
		"function applyTemplateFilters()",
		"let templateModeFilterEnabled = true;",
		// 実行モードの変更に連動してひな形も絞り込む。
		"templateModeFilterEnabled = true;\n    applyTemplateFilters();",
		// 「すべてのサンプル」でモード絞り込みも解除する。
		"templateModeFilterEnabled = false;",
		"templateSearch.addEventListener('input', applyTemplateFilters)",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js にひな形の絞り込み処理 %q がありません", required)
		}
	}
	// ジャンル選択中かつ検索が空なら、モード絞り込みを使わない (#545)。
	// 整形し直しで落ちないよう、空白を除いて比べる。
	compact := strings.Join(strings.Fields(app), "")
	for _, required := range []string{
		"constmodeFilterActive=templateModeFilterEnabled&&!(selectedGenres.size>0&&query==='');",
		"!modeFilterActive||modes.length===0||modes.includes(currentMode)",
	} {
		if !strings.Contains(compact, required) {
			t.Fatalf("app.js にジャンル選択時のモード絞り込み解除 %q がありません", required)
		}
	}

	style := readUIAsset(t, "style.css")
	for _, required := range []string{
		".template-genre-filters {",
		".template-mode-note {",
		".template-tag {",
	} {
		if !strings.Contains(style, required) {
			t.Fatalf("style.css にひな形の絞り込みスタイル %q がありません", required)
		}
	}
}

// ファイルやひな形を開いたとき、先頭の `### mode = ...` 宣言に合わせて
// 実行モードが自動で切り替わる処理が配線されていること（#457）。
func TestAutoRunModeSwitchIsWired(t *testing.T) {
	app := readUIAsset(t, "app.js")
	for _, required := range []string{
		"function parseDeclaredRunModes(code)",
		"function resolveAutoRunMode(declaredModes, currentMode)",
		"function applyAutoRunMode(code)",
		// 手動変更と同じ 'change' ハンドラに、バッジ・命令一覧・ひな形絞り込みの
		// 連動を任せる。
		"selectAppType.dispatchEvent(new Event('change'))",
		// ファイルを開く処理とひな形の読み込み処理の両方から適用する。
		"const autoRunMode = applyAutoRunMode(editor.value);",
		"const autoRunMode = applyAutoRunMode(t.code);",
	} {
		if !strings.Contains(app, required) {
			t.Fatalf("app.js に実行モードの自動切替処理 %q がありません", required)
		}
	}
}

// TestAutoRunModeRegressionRunsInNode は、文字列の有無ではなく実物の解析・
// 切替関数を Node で実行して確かめる（#457）。
func TestAutoRunModeRegressionRunsInNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("JavaScriptの確認にはNode.jsが必要です")
	}
	cmd := exec.Command(node, "testdata/run-mode-auto-switch-regression.cjs")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("実行モードの自動切替: %v\n%s", err, output)
	}
}

// 検索・置換ダイアログ (#464) のUI部品が揃っていること。
func TestSearchPanelAssets(t *testing.T) {
	html := readUIAsset(t, "index.html")
	for _, id := range []string{"btn-search", "search-panel", "search-find", "search-replace", "search-results", "search-replace-all", "search-panel.js"} {
		if !strings.Contains(html, id) {
			t.Fatalf("index.html に %q がありません", id)
		}
	}
	js := readUIAsset(t, "search-panel.js")
	for _, want := range []string{"replaceAll", "collect", "'f'"} {
		if !strings.Contains(js, want) {
			t.Fatalf("search-panel.js に %q がありません", want)
		}
	}
}
