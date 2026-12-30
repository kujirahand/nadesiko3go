// なでしこ3 GUI (gonako-gui) Frontend Script

document.addEventListener('DOMContentLoaded', () => {
  const editor = document.getElementById('editor');
  const lineNumbers = document.getElementById('line-numbers');
  // シンタックスハイライト部品 (editor-highlight.js)。
  // 別のエディタ部品に差し替えるときは、ここで生成するオブジェクトを
  // refresh() / setEnabled() / destroy() を持つ実装に置き換えればよい。
  const highlighter = (window.GonakoHighlighter && window.GonakoHighlighter.create(editor)) || null;
  const output = document.getElementById('output');
  const commandHelp = document.getElementById('command-help');
  const resultPanel = document.getElementById('panel-output-result');
  const helpPanel = document.getElementById('panel-output-help');
  const resultTab = document.getElementById('tab-output-result');
  const helpTab = document.getElementById('tab-output-help');
  const windowPreview = document.getElementById('window-preview');
  const docPreview = document.getElementById('doc-preview');
  const docFrame = document.getElementById('doc-frame');
  const btnRun = document.getElementById('btn-run');
  const btnStop = document.getElementById('btn-stop');
  const btnSyntaxCheck = document.getElementById('btn-syntax-check');
  const btnNew = document.getElementById('btn-new');
  const newMenu = document.getElementById('new-menu');
  const menuItemNewFile = document.getElementById('menu-item-new-file');
  const menuItemNewProject = document.getElementById('menu-item-new-project');
  const btnOpen = document.getElementById('btn-open');
  const btnSave = document.getElementById('btn-save');
  const btnToggleSidebar = document.getElementById('btn-toggle-sidebar');
  const btnClearLog = document.getElementById('btn-clear-log');
  const btnCopyLog = document.getElementById('btn-copy-log');
  const copyLogLabel = document.getElementById('copy-log-label');
  const btnCloseOutput = document.getElementById('btn-close-output');
  const btnToggleOutput = document.getElementById('btn-toggle-output');
  const paneOutput = document.getElementById('pane-output');
  const splitterH = document.getElementById('splitter-h');
  const paneEditor = document.querySelector('.pane-editor');
  const mainPane = document.querySelector('.main-pane');
  const selectAppType = document.getElementById('select-app-type');
  const btnRunModeHelp = document.getElementById('btn-run-mode-help');
  const modeBadge = document.getElementById('mode-badge');
  const charCount = document.getElementById('char-count');
  const cursorPos = document.getElementById('cursor-pos');
  const execStatus = document.getElementById('exec-status');
  const statusMsg = document.getElementById('status-msg');
  const versionInfo = document.getElementById('version-info');
  const activeFileName = document.getElementById('active-file-name');
  let activeGUIRunID = 0;
  // 未接続要素もDOM部品作成まで保持できるよう、画面内検索とは別に管理する。
  const guiElements = new Map();
  // 実行中かどうか。F5/Ctrl+R/Ctrl+Enterは実行ボタンのdisabledを見ないので、
  // これが無いと前の実行のポーリングが生きたまま次の実行が始まり、
  // 出力欄に両方の出力が混ざる。
  let runInFlight = false;
  // 停止ボタンの対象になる、実行中の本体の実行ID (#590)
  let currentRunID = 0;
  let outputPanelOpen = true;
  let editorLayoutBeforeOutputClose = null;

  // サイドバー & スプリッター要素
  const sidebar = document.getElementById('sidebar');
  const splitterV = document.getElementById('splitter-v');

  // ハンバーガーメニュー & モーダル要素
  const btnHamburger = document.getElementById('btn-hamburger');
  const hamburgerMenu = document.getElementById('hamburger-menu');
  const menuItemNew = document.getElementById('menu-item-new');
  const menuItemOpen = document.getElementById('menu-item-open');
  const menuItemSave = document.getElementById('menu-item-save');
  const menuItemSaveAs = document.getElementById('menu-item-save-as');
  const menuItemFormat = document.getElementById('menu-item-format');
  const menuItemFormatColon = document.getElementById('menu-item-format-colon');
  const menuItemAIProject = document.getElementById('menu-item-ai-project');
  const menuItemShortcuts = document.getElementById('menu-item-shortcuts');
  const menuItemAbout = document.getElementById('menu-item-about');
  const menuItemBuildApp = document.getElementById('menu-item-build-app');
  const menuItemGoBuild = document.getElementById('menu-item-go-build');
  const modalOverlay = document.getElementById('modal-overlay');
  const modalClose = document.getElementById('modal-close');
  const modalTitle = document.getElementById('modal-title');
  const modalBody = document.getElementById('modal-body');

  // 汎用インタラクティブダイアログ要素 (WebViewでalert/confirm/promptが効かない対策)
  const dialogOverlay = document.getElementById('dialog-overlay');
  const dialogTitle = document.getElementById('dialog-title');
  const dialogMessage = document.getElementById('dialog-message');
  const dialogInputWrapper = document.getElementById('dialog-input-wrapper');
  const dialogInput = document.getElementById('dialog-input');
  const dialogGobuildWrapper = document.getElementById('dialog-gobuild-wrapper');
  const dialogGobuildGui = document.getElementById('dialog-gobuild-gui');
  const dialogGobuildHelpBtn = document.getElementById('dialog-gobuild-help-btn');
  const dialogGobuildHelp = document.getElementById('dialog-gobuild-help');
  const dialogGobuildHelpText = document.getElementById('dialog-gobuild-help-text');
  const dialogBtnCancel = document.getElementById('dialog-btn-cancel');
  const dialogBtnDiscard = document.getElementById('dialog-btn-discard');
  const dialogBtnOk = document.getElementById('dialog-btn-ok');
  const dialogBtnClose = document.getElementById('dialog-btn-close');
  const dialogFooter = document.getElementById('dialog-footer');
  const dialogButtonsWrapper = document.getElementById('dialog-buttons-wrapper');
  const dialogListWrapper = document.getElementById('dialog-list-wrapper');
  const dialogList = document.getElementById('dialog-list');
  const dialogProgressWrapper = document.getElementById('dialog-progress-wrapper');

  // タブボタン
  const tabBtnCmd = document.getElementById('tab-btn-cmd');
  const tabBtnTemplate = document.getElementById('tab-btn-template');
  const tabBtnFile = document.getElementById('tab-btn-file');

  // タブコンテンツ
  const tabContentCmd = document.getElementById('tab-content-cmd');
  const tabContentTemplate = document.getElementById('tab-content-template');
  const tabContentFile = document.getElementById('tab-content-file');

  // 命令タブ要素
  const cmdSearch = document.getElementById('cmd-search');
  const cmdCount = document.getElementById('cmd-count');
  const cmdSearchClear = document.getElementById('cmd-search-clear');
  const cmdList = document.getElementById('cmd-list');
  const cmdSortGroupBtn = document.getElementById('cmd-sort-group');
  const cmdSortNameBtn = document.getElementById('cmd-sort-name');
  // 通常はグループのルートだけを表示し、利用者が開いたものだけを記録する。
  const expandedCmdGroups = new Set();
  let cmdSortMode = localStorage.getItem('gonako-cmd-sort-mode') || 'group';
  // 初回表示も実行モードに合わせる（#124）。実行モードはHTMLの初期値を使う。
  let cmdSource = selectAppType.value === 'wnako3' ? 'wnako' : 'gonako';

  // ひな形タブ要素
  const templateSearch = document.getElementById('template-search');
  const templateCount = document.getElementById('template-count');
  const templateListElem = document.getElementById('template-list');
  const templateModeNote = document.getElementById('template-mode-note');
  const templateGenreFilters = document.getElementById('template-genre-filters');
  const templateShowAll = document.getElementById('template-show-all');

  // ファイルタブ要素
  const btnFileRefresh = document.getElementById('btn-file-refresh');
  const btnFileUp = document.getElementById('btn-file-up');
  const currentDirDisplay = document.getElementById('current-dir-display');
  const fileList = document.getElementById('file-list');
  const btnOpenFolder = document.getElementById('btn-open-folder');
  const btnNewFolder = document.getElementById('btn-new-folder');
  const btnNewFile = document.getElementById('btn-new-file');
  const btnOpenTerminal = document.getElementById('btn-open-terminal');

  // ファイル項目の右クリック用コンテキストメニュー
  const fileContextMenu = document.getElementById('file-context-menu');
  const menuOpenEditor = document.getElementById('menu-open-editor');
  const menuRevealFinder = document.getElementById('menu-reveal-finder');
  const menuCopyPath = document.getElementById('menu-copy-path');
  const menuCopyRelativePath = document.getElementById('menu-copy-relative-path');
  const menuRenameFile = document.getElementById('menu-rename-file');
  const menuDeleteFile = document.getElementById('menu-delete-file');
  const labelRevealFinder = document.getElementById('label-reveal-finder');
  let selectedContextFile = null;

  let allCommands = [];
  // 読み込み済みの命令一覧を切り替え先ごとに覚えておく（再読込みを避ける）
  const commandCache = { gonako: null, wnako: null };
  let allTemplates = [];
  let currentDirPath = '';
  let parentDirPath = '';
  let homeDirPath = '';
  let desktopDirPath = '';
  let defaultDirPath = ''; // エディタのデフォルトフォルダ（設定値、なければドキュメントフォルダ）
  let hasLoadedFileList = false;
  let isLoadingFileList = false;
  let currentFilePath = '';
  let currentFileDisplayName = '新規プログラム.nako3';
  let currentFileEncoding = 'UTF-8';
  let currentTemplateBaseName = '';
  let savedContent = `// なでしこ3 プログラム\n「こんにちは」と表示。\n`;
  let isBinaryFile = false; // PNGなど文字コード範囲外のファイルを開いている間はtrue
  let currentOS = ''; // getAppInfo() から受け取る 'darwin' / 'windows' / 'linux'
  let currentAppVersion = ''; // getAppInfo() から受け取るバージョン番号
  let dialogInputIMEComposing = false;
  const defaultEditorPlaceholder = editor.getAttribute('placeholder') || '';

  dialogInput.addEventListener('compositionstart', () => {
    dialogInputIMEComposing = true;
  });
  dialogInput.addEventListener('compositionend', () => {
    dialogInputIMEComposing = false;
  });

  function isDialogIMEKeyEvent(event) {
    // WKWebViewでは変換中でもisComposingが取れない場合があるため、
    // compositionイベントの状態とIME入力を示すkeyCode=229も併用する。
    return event.isComposing || dialogInputIMEComposing || event.keyCode === 229;
  }

  // 初期プレースホルダー
  editor.value = savedContent;
  updateFileTitleDisplay();
  updateLineNumbers();
  updateCharCount();

  // --- サイドバーの表示/非表示トグル ---
  function toggleSidebar(force) {
    const isCollapsed = force !== undefined ? force : !sidebar.classList.contains('collapsed');
    sidebar.classList.toggle('collapsed', isCollapsed);
    if (splitterV) splitterV.classList.toggle('collapsed', isCollapsed);
    if (btnToggleSidebar) btnToggleSidebar.classList.toggle('active', !isCollapsed);
    try {
      localStorage.setItem('gonako-sidebar-collapsed', isCollapsed ? '1' : '0');
    } catch (e) {}
  }

  if (btnToggleSidebar) {
    btnToggleSidebar.addEventListener('click', () => toggleSidebar());
    // 保存されている状態があれば復元
    if (localStorage.getItem('gonako-sidebar-collapsed') === '1') {
      toggleSidebar(true);
    }
  }

  // --- タブ切り替え処理 ---
  function activateTab(activeBtn, activeContent) {
    [tabBtnCmd, tabBtnTemplate, tabBtnFile].forEach(btn => btn.classList.remove('active'));
    [tabContentCmd, tabContentTemplate, tabContentFile].forEach(c => c.classList.remove('active'));
    activeBtn.classList.add('active');
    activeContent.classList.add('active');
    closeContextMenu();
  }

  tabBtnCmd.addEventListener('click', () => {
    activateTab(tabBtnCmd, tabContentCmd);
    if (allCommands.length === 0) {
      loadCommands();
    }
  });

  tabBtnTemplate.addEventListener('click', () => {
    activateTab(tabBtnTemplate, tabContentTemplate);
    if (allTemplates.length === 0) {
      loadTemplates();
    } else {
      applyTemplateFilters();
    }
  });

  tabBtnFile.addEventListener('click', () => {
    activateTab(tabBtnFile, tabContentFile);
    if (!hasLoadedFileList && !isLoadingFileList) {
      loadDirectory(defaultDirPath || desktopDirPath || homeDirPath || '$DESKTOP');
    }
  });

  // --- 実行モード選択 ---
  // 4つの実行モードがある(#97, #63)。
  //   window     : インライン    --- エディタ内蔵の画面プレビューで実行する
  //   newwindow  : ウィンドウ(GUI) --- 別プロセス・別ウィンドウを起動して実行する
  //   cli        : コマンドライン(CLI) --- エディタ下部の出力欄に結果を表示する
  //   wnako3     : ブラウザ(wnako3) --- 別ウィンドウでブラウザ版なでしこ(タートル付き)として実行する(#63)
  const runModeLabels = { window: 'インライン', newwindow: 'ウィンドウ(GUI)', cli: 'コマンドライン(CLI)', wnako3: 'ブラウザ(wnako3)' };
  const runModeColors = {
    window: ['var(--accent-pink)', 'rgba(243, 139, 168, 0.15)'],
    newwindow: ['var(--accent-mauve, var(--accent-pink))', 'rgba(203, 166, 247, 0.15)'],
    wnako3: ['var(--accent-peach, var(--accent-pink))', 'rgba(250, 179, 135, 0.15)'],
    cli: ['var(--accent-teal)', 'rgba(148, 226, 213, 0.12)']
  };
  // [?]ボタン(#104)で表示する、各実行モードの説明。上のコメントと対応させる。
  const runModeDescriptions = {
    window: 'エディタ内蔵の画面プレビューで実行します。画面部品やGUIダイアログもエディタの中に表示され、母艦(ウィンドウ変更等)はエディタ自身のウィンドウに影響しません。',
    newwindow: 'gonako-gui自身を別プロセスとして起動し、新しいネイティブウィンドウで実行します。母艦のウィンドウ変更は、その新しいウィンドウ自身に効きます。',
    cli: '画面部品を使わず、エディタ下部の出力欄に表示結果だけを表示します。母艦はインラインと同じくエディタに影響しない疑似ウィンドウです。',
    wnako3: '別プロセス・別ウィンドウで、本家のブラウザ版なでしこ(wnako3)としてタートルグラフィックス付きで実行します。GONAKO関数実行/GONAKO実行でGo側(gonako)の命令も呼び出せます。'
  };
  function openRunModeHelpModal() {
    closeHamburger();
    modalTitle.textContent = '実行モードの説明';
    modalBody.innerHTML = `
      <table class="shortcuts-table">
        <thead>
          <tr>
            <th>種類</th>
            <th>説明</th>
          </tr>
        </thead>
        <tbody>
          ${Object.keys(runModeLabels).map(mode => `
            <tr>
              <td>${runModeLabels[mode]}</td>
              <td>${runModeDescriptions[mode] || ''}</td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    `;
    modalOverlay.style.display = 'flex';
  }
  btnRunModeHelp.addEventListener('click', openRunModeHelpModal);
  function updateRunModeBadge() {
    const mode = selectAppType.value;
    const [color, background] = runModeColors[mode] || runModeColors.window;
    modeBadge.textContent = runModeLabels[mode] || mode;
    modeBadge.style.color = color;
    modeBadge.style.background = background;
  }
  updateRunModeBadge();
  selectAppType.addEventListener('change', () => {
    const mode = selectAppType.value;
    updateRunModeBadge();
    // ブラウザ版で実行するときはwnako、それ以外はGo版の命令一覧を表示する（#124）。
    setCmdSource(mode === 'wnako3' ? 'wnako' : 'gonako');
    // ひな形も実行モードに合わせて絞り込む（#445）。
    templateModeFilterEnabled = true;
    applyTemplateFilters();
    setStatus(`実行モードを「${runModeLabels[mode] || mode}」に変更しました`);
  });

  // ファイル先頭のメタ情報はGo側のparseTemplateMetaと同じ規則で読む（#457）。
  // ただし行頭のBOMはJSのtrimで取り除かれるため、BOM付きファイルでも
  // 宣言を読める（この点だけGo側より寛容）。
  function parseDeclaredRunModes(code) {
    let modes = [];
    const validModes = new Set(Object.keys(runModeLabels));

    for (const [index, rawLine] of String(code).split('\n').entries()) {
      const trimmed = rawLine.replace(/\r$/, '').trim();
      if (trimmed === '') continue;
      if (index === 0 && trimmed.startsWith('#!')) continue;
      if (trimmed.startsWith('//')) continue;
      if (!trimmed.startsWith('###')) break;

      const value = trimmed.slice(3).trim();
      const equalIndex = value.indexOf('=');
      if (equalIndex === -1) continue;

      const key = value.slice(0, equalIndex).trim();
      if (key !== 'mode') continue;

      // mode行が複数ある場合は、ひな形メタ情報と同様に後の宣言を優先する。
      modes = value.slice(equalIndex + 1)
        .split(',')
        .map(item => item.trim())
        .filter(item => item !== '' && validModes.has(item));
    }
    return modes;
  }

  function resolveAutoRunMode(declaredModes, currentMode) {
    if (declaredModes.length === 0 || declaredModes.includes(currentMode)) return '';
    return declaredModes[0];
  }

  function applyAutoRunMode(code) {
    const declaredModes = parseDeclaredRunModes(code);
    const mode = resolveAutoRunMode(declaredModes, selectAppType.value);
    if (mode === '') return '';

    selectAppType.value = mode;
    selectAppType.dispatchEvent(new Event('change'));
    return mode;
  }

  // --- 汎用ダイアログ関数 (WebView対応) ---
  function showSaveConfirmDialog(filename) {
    return new Promise((resolve) => {
      dialogTitle.textContent = '保存確認';
      dialogMessage.textContent = `「${filename}」は変更されています。\n変更を保存しますか？`;
      dialogInputWrapper.style.display = 'none';
      dialogGobuildWrapper.style.display = 'none';
      dialogProgressWrapper.style.display = 'none';

      dialogBtnCancel.style.display = 'inline-flex';
      dialogBtnCancel.textContent = 'キャンセル';

      dialogBtnDiscard.style.display = 'inline-flex';
      dialogBtnDiscard.textContent = '保存せず開く';

      dialogBtnOk.style.display = 'inline-flex';
      dialogBtnOk.textContent = '保存して開く';

      dialogOverlay.style.display = 'flex';
      dialogBtnOk.focus();

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogBtnCancel.removeEventListener('click', onCancel);
        dialogBtnDiscard.removeEventListener('click', onDiscard);
        dialogBtnOk.removeEventListener('click', onOk);
      }

      function onCancel() {
        cleanup();
        resolve('cancel');
      }
      function onDiscard() {
        cleanup();
        resolve('discard');
      }
      function onOk() {
        cleanup();
        resolve('save');
      }

      dialogBtnCancel.addEventListener('click', onCancel);
      dialogBtnDiscard.addEventListener('click', onDiscard);
      dialogBtnOk.addEventListener('click', onOk);
    });
  }

  function showPromptDialog(title, message, defaultValue = '', okLabel = '保存') {
    return new Promise((resolve) => {
      dialogTitle.textContent = title;
      dialogMessage.textContent = message;
      dialogInputWrapper.style.display = 'block';
      dialogGobuildWrapper.style.display = 'none';
      dialogProgressWrapper.style.display = 'none';
      dialogInput.value = defaultValue;

      dialogBtnCancel.style.display = 'inline-flex';
      dialogBtnCancel.textContent = 'キャンセル';
      dialogBtnDiscard.style.display = 'none';
      dialogBtnOk.style.display = 'inline-flex';
      dialogBtnOk.textContent = okLabel;

      dialogOverlay.style.display = 'flex';
      dialogInput.focus();
      dialogInput.select();

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogBtnCancel.removeEventListener('click', onCancel);
        dialogBtnOk.removeEventListener('click', onOk);
        dialogInput.removeEventListener('keydown', onKeyDown);
      }

      function onCancel() {
        cleanup();
        resolve(null);
      }
      function onOk() {
        const val = dialogInput.value.trim();
        cleanup();
        resolve(val || null);
      }
      function onKeyDown(e) {
        if (isDialogIMEKeyEvent(e)) return;
        if (e.key === 'Enter') {
          e.preventDefault();
          onOk();
        } else if (e.key === 'Escape') {
          e.preventDefault();
          onCancel();
        }
      }

      dialogBtnCancel.addEventListener('click', onCancel);
      dialogBtnOk.addEventListener('click', onOk);
      dialogInput.addEventListener('keydown', onKeyDown);
    });
  }

  // 重い処理 (Go言語でビルド / 実行ファイル変換) の実行中に固まって
  // 見えないよう、モーダルの進捗ダイアログを出して待つ (#597)。
  // 処理は Go 側のバックグラウンドジョブで実行し、ポーリングで
  // 完了を受け取るので、その間も画面は応答する。
  // 戻り値の関数でダイアログを閉じる (何度呼んでも壊れない)。
  function showProgressDialog(title, message) {
    dialogTitle.textContent = title;
    dialogMessage.textContent = message;
    dialogInputWrapper.style.display = 'none';
    dialogGobuildWrapper.style.display = 'none';
    dialogButtonsWrapper.style.display = 'none';
    dialogListWrapper.style.display = 'none';
    dialogProgressWrapper.style.display = 'block';
    // 進捗表示中はボタン類を一切出さない
    dialogFooter.style.display = 'none';
    dialogBtnClose.style.display = 'none';
    dialogBtnCancel.style.display = 'none';
    dialogBtnDiscard.style.display = 'none';
    dialogBtnOk.style.display = 'none';
    dialogOverlay.style.display = 'flex';
    return () => {
      dialogOverlay.style.display = 'none';
      dialogProgressWrapper.style.display = 'none';
      dialogFooter.style.display = 'flex';
    };
  }

  function sleepMs(ms) {
    return new Promise((resolve) => setTimeout(resolve, ms));
  }

  // startFn が返すジョブIDをポーリングし、結果の JSON 文字列を返す。
  async function runBuildJob(startFn) {
    const jobID = await startFn();
    for (;;) {
      await sleepMs(300);
      const st = JSON.parse(await window.pollBuildJob(jobID));
      if (st.done) return st.result || '';
    }
  }

  // 「Go言語でビルド」ダイアログのヘルプ本文。取得は1回だけ行いキャッシュする。
  let goBuildHelpCache = null;
  async function fetchGoBuildHelp() {
    if (goBuildHelpCache !== null) return goBuildHelpCache;
    let text = 'ヘルプは docs/gobuild-native.md をご覧ください。';
    if (typeof window.getGoBuildNativeHelp === 'function') {
      try {
        const res = await window.getGoBuildNativeHelp();
        if (typeof res === 'string' && res) text = res;
      } catch (err) {
        console.error('ヘルプの取得に失敗:', err);
      }
    }
    goBuildHelpCache = text;
    return text;
  }

  // 出力先の入力欄とGUIチェックを持つダイアログ。{outPath, gui} かキャンセルで null を返す。
  function showGoBuildDialog(title, message, defaultOut) {
    return new Promise((resolve) => {
      dialogTitle.textContent = title;
      dialogMessage.textContent = message;
      dialogInputWrapper.style.display = 'block';
      dialogInput.value = defaultOut;
      dialogGobuildWrapper.style.display = 'block';
      dialogGobuildGui.checked = false;
      dialogGobuildHelp.style.display = 'none';
      dialogGobuildHelpText.textContent = '';

      dialogBtnCancel.style.display = 'inline-flex';
      dialogBtnCancel.textContent = 'キャンセル';
      dialogBtnDiscard.style.display = 'none';
      dialogBtnOk.style.display = 'inline-flex';
      dialogBtnOk.textContent = 'コンパイル';

      dialogOverlay.style.display = 'flex';
      dialogInput.focus();
      dialogInput.select();

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogGobuildWrapper.style.display = 'none';
        dialogProgressWrapper.style.display = 'none';
        dialogBtnCancel.removeEventListener('click', onCancel);
        dialogBtnOk.removeEventListener('click', onOk);
        dialogInput.removeEventListener('keydown', onKeyDown);
        dialogGobuildHelpBtn.removeEventListener('click', onHelp);
      }

      function onCancel() {
        cleanup();
        resolve(null);
      }
      function onOk() {
        const val = dialogInput.value.trim();
        const gui = dialogGobuildGui.checked;
        cleanup();
        resolve(val ? { outPath: val, gui } : null);
      }
      async function onHelp() {
        if (dialogGobuildHelp.style.display !== 'none') {
          dialogGobuildHelp.style.display = 'none';
          return;
        }
        dialogGobuildHelpText.textContent = await fetchGoBuildHelp();
        dialogGobuildHelp.style.display = 'block';
      }
      function onKeyDown(e) {
        if (isDialogIMEKeyEvent(e)) return;
        if (e.key === 'Enter') {
          e.preventDefault();
          onOk();
        } else if (e.key === 'Escape') {
          e.preventDefault();
          onCancel();
        }
      }

      dialogBtnCancel.addEventListener('click', onCancel);
      dialogBtnOk.addEventListener('click', onOk);
      dialogInput.addEventListener('keydown', onKeyDown);
      dialogGobuildHelpBtn.addEventListener('click', onHelp);
    });
  }

  function showConfirmDialog(title, message, okLabel = '作成') {
    return new Promise((resolve) => {
      dialogTitle.textContent = title;
      dialogMessage.textContent = message;
      dialogInputWrapper.style.display = 'none';
      dialogGobuildWrapper.style.display = 'none';
      dialogProgressWrapper.style.display = 'none';

      dialogBtnCancel.style.display = 'inline-flex';
      dialogBtnCancel.textContent = 'キャンセル';
      dialogBtnDiscard.style.display = 'none';
      dialogBtnOk.style.display = 'inline-flex';
      dialogBtnOk.textContent = okLabel;

      dialogOverlay.style.display = 'flex';
      dialogBtnOk.focus();

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogBtnCancel.removeEventListener('click', onCancel);
        dialogBtnOk.removeEventListener('click', onOk);
      }
      function onCancel() {
        cleanup();
        resolve(false);
      }
      function onOk() {
        cleanup();
        resolve(true);
      }
      dialogBtnCancel.addEventListener('click', onCancel);
      dialogBtnOk.addEventListener('click', onOk);
    });
  }

  function showAlertDialog(title, message) {
    return new Promise((resolve) => {
      dialogTitle.textContent = title;
      dialogMessage.textContent = message;
      dialogInputWrapper.style.display = 'none';
      dialogGobuildWrapper.style.display = 'none';
      dialogProgressWrapper.style.display = 'none';

      dialogBtnCancel.style.display = 'none';
      dialogBtnDiscard.style.display = 'none';
      dialogBtnOk.style.display = 'inline-flex';
      dialogBtnOk.textContent = 'OK';

      dialogOverlay.style.display = 'flex';
      dialogBtnOk.focus();

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogBtnOk.removeEventListener('click', onOk);
      }
      function onOk() {
        cleanup();
        resolve();
      }
      dialogBtnOk.addEventListener('click', onOk);
    });
  }

  async function showCanvasRequest(message) {
    try {
      const request = JSON.parse(message);
      const canvas = guiElements.get(Number(request.handle)) || windowPreview.querySelector(`[data-gonako-handle="${request.handle}"]`);
      if (!canvas || canvas.tagName !== 'CANVAS') throw new Error('描画先のキャンバスが見つかりません。');
      if (request.action === 'save') {
        return { text: canvas.toDataURL('image/png'), accepted: true };
      }
      const memory = request.action === 'memoryImage';
      if (!memory && request.action !== 'image') throw new Error('キャンバスの要求が不正です。');
      let image;
      let cache;
      if (memory) {
        cache = showCanvasRequest.memoryImages ||= new Map();
        const hit = cache.get(request.imageKey);
        if (hit && hit.revision === request.revision) {
          image = hit.image;
          cache.delete(request.imageKey);
          cache.set(request.imageKey, hit);
        } else if (!request.source) {
          return { text: 'cache-miss', accepted: true };
        }
      }
      if (!image) {
        image = new Image();
        await new Promise((resolve, reject) => {
          image.onload = resolve;
          image.onerror = () => reject(new Error('画像を読み込めませんでした。'));
          image.src = request.source;
        });
        if (memory) {
          // 以前の版は置き換え、最近使った画像だけを残す。
          cache.delete(request.imageKey);
          cache.set(request.imageKey, { revision: request.revision, image });
          let pixels = 0;
          for (const entry of cache.values()) pixels += entry.image.naturalWidth * entry.image.naturalHeight;
          while (cache.size > 32 || (cache.size > 1 && pixels > 16_777_216)) {
            const first = cache.keys().next().value;
            const evicted = cache.get(first).image;
            pixels -= evicted.naturalWidth * evicted.naturalHeight;
            cache.delete(first);
          }
        }
      }
      const ctx = canvas.getContext('2d');
      if (!ctx) throw new Error('キャンバスに描画できません。');
      ctx.save();
      try {
        ctx.strokeStyle = '#000000';
        ctx.strokeStyle = request.strokeColor || '#000000';
        ctx.lineWidth = request.lineWidth || 1;
        if (request.transform) ctx.setTransform(...request.transform);
        ctx.drawImage(image, ...request.coordinates);
        const [x, y, width = image.naturalWidth, height = image.naturalHeight] = request.coordinates;
        if (!memory) ctx.strokeRect(x, y, width, height);
      } finally {
        ctx.restore();
      }
      return { text: '', accepted: true };
    } catch (err) {
      return { text: String(err.message || err), accepted: false };
    }
  }

  function showNakoDialog(request) {
    if (request.kind === 'canvas') return showCanvasRequest(request.message);
    if (request.kind === 'buttons' || request.kind === 'list') {
      return showNakoChoiceDialog(request);
    }
    if (request.kind === 'custom') {
      return showNakoCustomDialog(request);
    }
    return new Promise((resolve) => {
      const isPrompt = request.kind === 'prompt';
      const isConfirm = request.kind === 'confirm';
      dialogTitle.textContent = isPrompt ? '入力' : (isConfirm ? '確認' : 'メッセージ');
      dialogMessage.textContent = request.message || '';
      dialogInputWrapper.style.display = isPrompt ? 'block' : 'none';
      dialogInput.value = '';
      dialogBtnClose.style.display = 'none';
      dialogButtonsWrapper.style.display = 'none';
      dialogListWrapper.style.display = 'none';
      dialogFooter.style.display = 'flex';

      dialogBtnCancel.style.display = (isPrompt || isConfirm) ? 'inline-flex' : 'none';
      dialogBtnCancel.textContent = 'キャンセル';
      dialogBtnDiscard.style.display = 'none';
      dialogBtnOk.style.display = 'inline-flex';
      dialogBtnOk.textContent = 'OK';
      dialogOverlay.style.display = 'flex';
      (isPrompt ? dialogInput : dialogBtnOk).focus();

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogBtnCancel.removeEventListener('click', onCancel);
        dialogBtnOk.removeEventListener('click', onOk);
        dialogInput.removeEventListener('keydown', onKeyDown);
      }
      function onCancel() {
        cleanup();
        resolve({ text: '', accepted: false });
      }
      function onOk() {
        const text = isPrompt ? dialogInput.value : '';
        cleanup();
        resolve({ text, accepted: true });
      }
      function onKeyDown(e) {
        if (isDialogIMEKeyEvent(e)) return;
        if (e.key === 'Enter') {
          e.preventDefault();
          onOk();
        } else if (e.key === 'Escape' && (isPrompt || isConfirm)) {
          e.preventDefault();
          onCancel();
        }
      }

      dialogBtnCancel.addEventListener('click', onCancel);
      dialogBtnOk.addEventListener('click', onOk);
      dialogInput.addEventListener('keydown', onKeyDown);
    });
  }

  // 「ボタン選択」「リスト選択」用のダイアログ。request.messageには
  // {label, items} をJSON化したものが入っている（guilib.showChoiceDialog参照）。
  // [x]で閉じる、またはリストのキャンセルは { text: '', accepted: false } を返す。
  function showNakoChoiceDialog(request) {
    return new Promise((resolve) => {
      let payload = {};
      try {
        payload = JSON.parse(request.message || '{}');
      } catch (e) {
        payload = {};
      }
      const items = Array.isArray(payload.items) ? payload.items : [];
      const isButtons = request.kind === 'buttons';

      dialogTitle.textContent = payload.label || (isButtons ? 'ボタン選択' : 'リスト選択');
      dialogMessage.textContent = '';
      dialogInputWrapper.style.display = 'none';
      dialogBtnClose.style.display = 'inline-flex';

      dialogButtonsWrapper.innerHTML = '';
      dialogButtonsWrapper.style.display = isButtons ? 'flex' : 'none';
      dialogListWrapper.style.display = isButtons ? 'none' : 'block';
      dialogList.innerHTML = '';
      items.forEach((label) => {
        const opt = document.createElement('option');
        opt.value = label;
        opt.textContent = label;
        dialogList.appendChild(opt);
      });
      if (!isButtons && items.length > 0) {
        dialogList.selectedIndex = 0;
      }

      dialogFooter.style.display = isButtons ? 'none' : 'flex';
      dialogBtnCancel.style.display = isButtons ? 'none' : 'inline-flex';
      dialogBtnCancel.textContent = 'キャンセル';
      dialogBtnDiscard.style.display = 'none';
      dialogBtnOk.style.display = isButtons ? 'none' : 'inline-flex';
      dialogBtnOk.textContent = 'OK';

      dialogOverlay.style.display = 'flex';

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogButtonsWrapper.innerHTML = '';
        dialogButtonsWrapper.style.display = 'none';
        dialogListWrapper.style.display = 'none';
        dialogFooter.style.display = 'flex';
        dialogBtnClose.style.display = 'none';
        dialogBtnClose.removeEventListener('click', onClose);
        dialogBtnCancel.removeEventListener('click', onCancel);
        dialogBtnOk.removeEventListener('click', onOk);
        document.removeEventListener('keydown', onKeyDown, true);
      }
      function finish(text, accepted) {
        cleanup();
        resolve({ text, accepted });
      }
      function onClose() { finish('', false); }
      function onCancel() { finish('', false); }
      function onOk() { finish(dialogList.value, true); }
      function onKeyDown(e) {
        if (isDialogIMEKeyEvent(e)) return;
        if (e.key === 'Escape') {
          e.preventDefault();
          onClose();
        } else if (e.key === 'Enter' && !isButtons) {
          e.preventDefault();
          onOk();
        }
      }

      if (isButtons) {
        items.forEach((label) => {
          const btn = document.createElement('button');
          btn.type = 'button';
          btn.textContent = label;
          btn.addEventListener('click', () => finish(label, true));
          dialogButtonsWrapper.appendChild(btn);
        });
      }

      dialogBtnClose.addEventListener('click', onClose);
      dialogBtnCancel.addEventListener('click', onCancel);
      dialogBtnOk.addEventListener('click', onOk);
      document.addEventListener('keydown', onKeyDown, true);

      const focusTarget = isButtons
        ? (dialogButtonsWrapper.querySelector('button') || dialogBtnClose)
        : dialogList;
      focusTarget.focus();
    });
  }

  // 「カスタムダイアログ表示」用のダイアログ。request.messageには
  // {html, items} をJSON化したものが入っている（guilib.cmdCustomDialog参照）。
  // htmlはそのままdialogMessageに挿入し、itemsをボタンラベルとして並べる。
  // [x]で閉じると { text: '', accepted: false } を返す。
  function showNakoCustomDialog(request) {
    return new Promise((resolve) => {
      let payload = {};
      try {
        payload = JSON.parse(request.message || '{}');
      } catch (e) {
        payload = {};
      }
      const items = Array.isArray(payload.items) ? payload.items : [];

      dialogTitle.textContent = 'ダイアログ';
      dialogMessage.innerHTML = payload.html || '';
      dialogInputWrapper.style.display = 'none';
      dialogBtnClose.style.display = 'inline-flex';

      dialogButtonsWrapper.innerHTML = '';
      dialogButtonsWrapper.style.display = 'flex';
      dialogListWrapper.style.display = 'none';

      dialogFooter.style.display = 'none';
      dialogBtnCancel.style.display = 'none';
      dialogBtnDiscard.style.display = 'none';
      dialogBtnOk.style.display = 'none';

      dialogOverlay.style.display = 'flex';

      function cleanup() {
        dialogOverlay.style.display = 'none';
        dialogMessage.innerHTML = '';
        dialogButtonsWrapper.innerHTML = '';
        dialogButtonsWrapper.style.display = 'none';
        dialogFooter.style.display = 'flex';
        dialogBtnClose.style.display = 'none';
        dialogBtnClose.removeEventListener('click', onClose);
        document.removeEventListener('keydown', onKeyDown, true);
      }
      function finish(text, accepted) {
        cleanup();
        resolve({ text, accepted });
      }
      function onClose() { finish('', false); }
      function onKeyDown(e) {
        if (e.key === 'Escape') {
          e.preventDefault();
          onClose();
        }
      }

      items.forEach((label) => {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.textContent = label;
        btn.addEventListener('click', () => finish(label, true));
        dialogButtonsWrapper.appendChild(btn);
      });

      dialogBtnClose.addEventListener('click', onClose);
      document.addEventListener('keydown', onKeyDown, true);

      (dialogButtonsWrapper.querySelector('button') || dialogBtnClose).focus();
    });
  }

  function parseBoundJSON(raw) {
    return typeof raw === 'string' ? JSON.parse(raw) : raw;
  }

  async function waitForNakoRun(runId, isWindowMode) {
    for (;;) {
      const status = parseBoundJSON(await window.pollNakoRun(runId));
      // 実行が終わるのを待たず、ポーリングのたびに途中経過の出力・GUI操作を
      // 反映する。ここで捨てると『表示』がプログラム終了までまとめて
      // 出なくなってしまう（#48）。
      // ウィンドウモードでは『表示』が画面プレビューにも描かれるので、
      // 下の出力欄には出さない。両方に出すと同じ文字が二重に見える。
      if (!isWindowMode) appendGUIOutput(status.output || '');
      if (status.operations && status.operations.length > 0) {
        if (isWindowMode) {
          windowPreview.style.display = 'block';
          activeGUIRunID = runId;
        }
        applyGUIOperations(status.operations);
      }
      if (status.dialog) {
        const answer = await showNakoDialog(status.dialog);
        await window.resolveNakoDialog(runId, status.dialog.id, answer.text, answer.accepted);
        continue;
      }
      if (status.done) {
        const result = status.result || { ok: false, error: '実行結果がありません。' };
        // インライン実行では、画面部品が一度も無くてもタイマーを回す。
        // activeGUIRunID は画面操作が届いたときだけ入るので、『表示』だけの
        // 時計などはここで実行IDを補う (#528)。
        if (isWindowMode && result.ok) {
          activeGUIRunID = activeGUIRunID || runId;
          startGUIPump();
        }
        return result;
      }
      await new Promise(resolve => setTimeout(resolve, 20));
    }
  }

  // --- ハンバーガーメニュー・モーダル処理 ---
  function toggleHamburger() {
    const isShown = hamburgerMenu.style.display === 'flex';
    hamburgerMenu.style.display = isShown ? 'none' : 'flex';
  }

  function closeHamburger() {
    if (hamburgerMenu) hamburgerMenu.style.display = 'none';
  }

  function toggleNewMenu() {
    if (!newMenu) return;
    const isShown = newMenu.style.display === 'flex';
    newMenu.style.display = isShown ? 'none' : 'flex';
  }

  function closeNewMenu() {
    if (newMenu) newMenu.style.display = 'none';
  }

  btnHamburger.addEventListener('click', (e) => {
    e.stopPropagation();
    toggleHamburger();
  });

  if (btnNew) {
    btnNew.addEventListener('click', (e) => {
      e.stopPropagation();
      toggleNewMenu();
    });
  }

  document.addEventListener('click', (e) => {
    if (hamburgerMenu && !hamburgerMenu.contains(e.target) && e.target !== btnHamburger) {
      closeHamburger();
    }
    if (newMenu && !newMenu.contains(e.target) && !(btnNew && btnNew.contains(e.target))) {
      closeNewMenu();
    }
    if (fileContextMenu && !fileContextMenu.contains(e.target)) {
      closeContextMenu();
    }
  });

  function openShortcutsModal() {
    closeHamburger();
    modalTitle.textContent = 'ショートカットキー一覧';
    modalBody.innerHTML = `
      <table class="shortcuts-table">
        <thead>
          <tr>
            <th>ショートカットキー</th>
            <th>動作</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>N</kbd> / <kbd>Cmd</kbd> + <kbd>N</kbd></td>
            <td>新規作成</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>O</kbd> / <kbd>Cmd</kbd> + <kbd>O</kbd></td>
            <td>ファイルを開く</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>S</kbd> / <kbd>Cmd</kbd> + <kbd>S</kbd></td>
            <td>ファイルを保存</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>Shift</kbd> + <kbd>S</kbd> / <kbd>Cmd</kbd> + <kbd>Shift</kbd> + <kbd>S</kbd></td>
            <td>名前を付けて保存</td>
          </tr>
          <tr>
            <td><kbd>F5</kbd></td>
            <td>プログラムを実行</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>R</kbd> / <kbd>Cmd</kbd> + <kbd>R</kbd></td>
            <td>プログラムを実行</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>Enter</kbd> / <kbd>Cmd</kbd> + <kbd>Enter</kbd></td>
            <td>プログラムを実行</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>B</kbd> / <kbd>Cmd</kbd> + <kbd>B</kbd></td>
            <td>ツールパネルの表示/非表示</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>C</kbd> / <kbd>Cmd</kbd> + <kbd>C</kbd></td>
            <td>選択範囲をコピー</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>V</kbd> / <kbd>Cmd</kbd> + <kbd>V</kbd></td>
            <td>クリップボードから貼り付け</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>X</kbd> / <kbd>Cmd</kbd> + <kbd>X</kbd></td>
            <td>選択範囲を切り取り</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>A</kbd> / <kbd>Cmd</kbd> + <kbd>A</kbd></td>
            <td>すべて選択</td>
          </tr>
          <tr>
            <td><kbd>Tab</kbd></td>
            <td>タブ文字（インデント）を挿入</td>
          </tr>
          <tr>
            <td><kbd>Ctrl</kbd> + <kbd>L</kbd></td>
            <td>実行ログを消去</td>
          </tr>
          <tr>
            <td><kbd>Esc</kbd></td>
            <td>ダイアログを閉じる</td>
          </tr>
        </tbody>
      </table>
    `;
    modalOverlay.style.display = 'flex';
  }

  function openAboutModal() {
    closeHamburger();
    modalTitle.textContent = 'バージョン情報';
    modalBody.innerHTML = `
      <div style="text-align:center;padding:12px 0;">
        <div style="font-size:36px;margin-bottom:8px;">🌸</div>
        <h4 style="font-size:16px;color:var(--accent-pink);margin-bottom:6px;">なでしこ3 GUI (gonako-gui)</h4>
        <p style="font-size:12px;color:var(--text-muted);margin-bottom:12px;">バージョン: v${currentAppVersion} (Go言語版)</p>
        <p style="font-size:12px;line-height:1.6;color:var(--text-main);">
          日本語プログラミング言語「なでしこ3」のGoネイティブデスクトップGUI環境です。
        </p>
      </div>
    `;
    modalOverlay.style.display = 'flex';
  }

  function closeModal() {
    modalOverlay.style.display = 'none';
  }

  menuItemShortcuts.addEventListener('click', openShortcutsModal);
  menuItemAbout.addEventListener('click', openAboutModal);

  // --- テーマ切り替え (#112) ---
  // 実際の配色はgonako-guiが<html data-gonako-theme>で切り替える。
  const themeOrder = ['自動', 'ライト', 'ダーク'];
  const menuItemTheme = document.getElementById('menu-item-theme');
  const menuItemThemeLabel = document.getElementById('menu-item-theme-label');
  let currentTheme = '自動';

  function showTheme(theme) {
    currentTheme = theme;
    if (menuItemThemeLabel) menuItemThemeLabel.textContent = `テーマ: ${theme}`;
  }

  if (menuItemTheme) {
    if (typeof window.getEditorTheme === 'function') {
      window.getEditorTheme().then(showTheme).catch(() => {});
    } else {
      menuItemTheme.style.display = 'none';
    }
    menuItemTheme.addEventListener('click', async () => {
      if (typeof window.setEditorTheme !== 'function') return;
      const next = themeOrder[(themeOrder.indexOf(currentTheme) + 1) % themeOrder.length];
      try {
        showTheme(await window.setEditorTheme(next));
        setStatus(`テーマを「${next}」に変更しました`);
      } catch (err) {
        setStatus(`テーマの変更エラー: ${err.message || err}`);
        window.getEditorTheme().then(showTheme).catch(() => {});
      }
    });
  }

  // --- プロジェクトパス（デフォルトフォルダ）の設定 (#554) ---
  // ファイルを開く・保存するときの既定のフォルダ。未設定ならドキュメントフォルダ。
  const menuItemDefaultFolder = document.getElementById('menu-item-default-folder');
  // folder は設定値（未設定なら空）、effective は実際に使われるフォルダ。
  let defaultFolderState = { folder: '', effective: '' };

  function showDefaultFolder(state) {
    defaultFolderState = {
      folder: (state && state.folder) || '',
      effective: (state && state.effective) || '',
    };
    if (defaultFolderState.effective) defaultDirPath = defaultFolderState.effective;
  }

  async function changeDefaultFolder(request) {
    try {
      const raw = await request();
      if (raw === null || raw === undefined) return;
      showDefaultFolder(parseBoundJSON(raw));
      closeModal();
      await loadDirectory(defaultDirPath);
      setStatus(`プロジェクトパスを「${defaultDirPath}」に変更しました`);
    } catch (err) {
      setStatus(`プロジェクトパスの変更エラー: ${err.message || err}`);
      await showAlertDialog('変更できません', `${err.message || err}`);
    }
  }

  function openDefaultFolderModal() {
    closeHamburger();
    modalTitle.textContent = 'プロジェクトパスを変更';
    modalBody.innerHTML = `
      <p style="font-size:12px;line-height:1.6;margin-bottom:8px;">ファイルを開く・保存するときの既定のフォルダーです。</p>
      <p id="default-folder-path" style="font-size:12px;word-break:break-all;margin-bottom:12px;"></p>
      <div style="display:flex;gap:8px;flex-wrap:wrap;justify-content:flex-end;">
        <button type="button" id="default-folder-choose" class="btn btn-secondary">任意フォルダを指定</button>
        <button type="button" id="default-folder-reset" class="btn btn-secondary">ドキュメントを指定</button>
      </div>
    `;
    document.getElementById('default-folder-path').textContent = defaultFolderState.effective || defaultDirPath;
    document.getElementById('default-folder-choose').addEventListener('click', () => changeDefaultFolder(async () => {
      const chosen = await window.chooseEditorDefaultFolder();
      return chosen ? window.setEditorDefaultFolder(chosen) : null;
    }));
    document.getElementById('default-folder-reset').addEventListener('click', () => {
      changeDefaultFolder(() => window.setEditorDefaultFolder(''));
    });
    modalOverlay.style.display = 'flex';
  }

  if (menuItemDefaultFolder) {
    if (typeof window.getEditorDefaultFolder === 'function') {
      Promise.resolve(window.getEditorDefaultFolder())
        .then(raw => showDefaultFolder(parseBoundJSON(raw)))
        .catch(() => {});
    } else {
      menuItemDefaultFolder.style.display = 'none';
    }
    menuItemDefaultFolder.addEventListener('click', openDefaultFolderModal);
  }

  // --- AI開発用プロジェクト作成 ---
  async function createAIProjectFromCurrentFolder() {
    closeHamburger();
    if (typeof window.createAIProject !== 'function') {
      await showAlertDialog('作成できません', 'この機能は gonako-gui 上でのみ使えます。');
      return;
    }

    const targetDir = (currentFilePath ? pathDirName(currentFilePath) : '') || currentDirPath || defaultDirPath || desktopDirPath || homeDirPath;
    if (!targetDir) {
      await showAlertDialog('作成できません', '保存先のフォルダが分かりません。先にファイルを開くか、ファイルタブでフォルダを表示してください。');
      return;
    }

    const confirmed = await showConfirmDialog(
      'AI用の雛形を作成',
      `次のフォルダへAGENTS.mdを作成します。\n既存のファイルは上書きしません。\n\n${targetDir}`,
      '作成'
    );
    if (!confirmed) return;

    menuItemAIProject.disabled = true;
    setStatus('AI用の雛形を作成中...');
    try {
      const res = await window.createAIProject(targetDir);
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (!data.ok) {
        setStatus(`作成エラー: ${data.error}`);
        await showAlertDialog('作成エラー', data.error || 'AI用の雛形を作成できませんでした。');
        return;
      }

      activateTab(tabBtnFile, tabContentFile);
      toggleSidebar(false);
      await loadDirectory(data.path);
      const files = (data.files || ['AGENTS.md']).join('\n');
      setStatus(`AI用の雛形を作成しました: ${data.path}`);
      await showAlertDialog('AI用の雛形を作成しました', `${data.path}\n\n作成したファイル:\n${files}`);
    } catch (err) {
      console.error('AI用ひな形作成エラー:', err);
      setStatus(`作成エラー: ${err.message || err}`);
      await showAlertDialog('作成エラー', `${err.message || err}`);
    } finally {
      menuItemAIProject.disabled = false;
    }
  }

  menuItemAIProject.addEventListener('click', createAIProjectFromCurrentFolder);

  // --- フォルダを実行ファイルに変換 ---
  function pathDirName(p) {
    const i = Math.max(p.lastIndexOf('/'), p.lastIndexOf('\\'));
    return i > 0 ? p.slice(0, i) : p;
  }

  function pathBaseName(p) {
    const i = Math.max(p.lastIndexOf('/'), p.lastIndexOf('\\'));
    return i >= 0 ? p.slice(i + 1) : p;
  }

  // 開いているファイルをメインにして、そのフォルダ以下を1つの実行ファイルに梱包する。
  // .nako3 なら起動と同時にそのプログラムを実行し、.html ならWebViewで開くアプリになる。
  async function buildAppFromCurrentFolder() {
    closeHamburger();
    if (typeof window.startBuildAppFromFolder !== 'function' || typeof window.pollBuildJob !== 'function') {
      await showAlertDialog('変換できません', 'この機能は gonako-gui 上でのみ使えます。');
      return;
    }
    if (!currentFilePath || isBinaryFile) {
      await showAlertDialog('変換できません',
        'メインにするファイル (.nako3 または .html) を、ファイルタブから開いてください。');
      return;
    }

    const ext = (/\.([^.\\/]+)$/.exec(currentFileDisplayName) || ['', ''])[1].toLowerCase();
    const isProgram = ext === 'nako3' || ext === 'nako';
    const isHTML = ext === 'html' || ext === 'htm';
    if (!isProgram && !isHTML) {
      await showAlertDialog('変換できません',
        `『${currentFileDisplayName}』は変換できません。\nなでしこプログラム (.nako3) かHTMLファイル (.html) を開いてください。`);
      return;
    }

    // ディスク上のファイルを梱包するので、編集中の内容は先に保存しておく
    if (editor.value !== savedContent && !(await saveFile())) return;

    const folder = pathDirName(currentFilePath);
    const isWindows = currentOS === 'windows';
    const sep = isWindows ? '\\' : '/';
    // macOSは .app フォルダ、Windowsは .exe、それ以外は拡張子なしの実行ファイル
    const outExt = isWindows ? '.exe' : (currentOS === 'darwin' ? '.app' : '');
    // 出力先は1つ上のフォルダ。梱包するフォルダの中に置くと自分自身を巻き込む
    const defaultOut = `${pathDirName(folder)}${sep}app${outExt}`;

    const kindLabel = isProgram ? 'プログラムを実行するアプリ' : 'HTMLを表示するアプリ';
    const outPath = await showPromptDialog('このフォルダを実行ファイルに変換',
      `フォルダ『${folder}』以下をすべて梱包し、${kindLabel}を作ります。\n` +
      `メインファイル: ${currentFileDisplayName}\n\n出力先のパス:`,
      defaultOut);
    if (!outPath) return;

    const title = pathBaseName(outPath).replace(/\.(exe|app)$/i, '');
    setStatus('実行ファイルに変換中...');
    menuItemBuildApp.disabled = true;
    const closeProgress = showProgressDialog('実行ファイルに変換',
      '実行ファイルに変換しています。しばらくお待ちください…');
    try {
      const res = await runBuildJob(() => window.startBuildAppFromFolder(folder, currentFilePath, outPath, title));
      // 結果アラートを出す前に進捗ダイアログを閉じる
      closeProgress();
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (data.ok) {
        setStatus(data.warning ? `変換完了（警告あり）: ${data.path}` : `変換完了: ${data.path}`);
        let message = `${data.path}\nサイズ: ${formatBytes(data.size)}`;
        if (data.warning) {
          message += `\n\n警告: ${data.warning}`;
          if (Array.isArray(data.leftover) && data.leftover.length > 0) {
            message += `\n残ったファイル: ${data.leftover.join('\n')}`;
          }
        }
        await showAlertDialog(data.warning ? '変換しました（警告あり）' : '変換しました', message);
        if (typeof window.revealInFinder === 'function') {
          window.revealInFinder(data.path);
        }
      } else {
        setStatus(`変換エラー: ${data.error}`);
        await showAlertDialog('変換エラー', data.error || '変換に失敗しました。');
      }
    } catch (err) {
      // エラー表示より先に進捗を閉じる (閉じないとフッターが隠れた
      // ままアラートが出て、OKボタンを押せなくなる)。
      closeProgress();
      console.error('変換エラー:', err);
      await showAlertDialog('変換エラー', `${err.message || err}`);
    } finally {
      closeProgress();
      menuItemBuildApp.disabled = false;
    }
  }

  // 開いているなでしこプログラムをGo言語のソースに変換し、go buildで
  // ネイティブ実行ファイルにする（AGENTS.md §12・docs/gogen.md）。
  // 実行ファイルの隣に なでしこ3 Go版 のソースが無ければ、Go側が
  // GitHubから最新masterを自動でダウンロードしてから使う。
  async function buildWithGoFromCurrentFile() {
    closeHamburger();
    if (typeof window.startBuildWithGo !== 'function' || typeof window.pollBuildJob !== 'function') {
      await showAlertDialog('ビルドできません', 'この機能は gonako-gui 上でのみ使えます。');
      return;
    }
    if (!currentFilePath || isBinaryFile) {
      await showAlertDialog('ビルドできません',
        'ビルドするファイル (.nako3) を、ファイルタブから開いてください。');
      return;
    }
    const ext = (/\.([^.\\/]+)$/.exec(currentFileDisplayName) || ['', ''])[1].toLowerCase();
    if (ext !== 'nako3' && ext !== 'nako') {
      await showAlertDialog('ビルドできません',
        `『${currentFileDisplayName}』はビルドできません。なでしこプログラム (.nako3) を開いてください。`);
      return;
    }

    // ディスク上のファイルをビルドするので、編集中の内容は先に保存しておく
    if (editor.value !== savedContent && !(await saveFile())) return;

    const folder = pathDirName(currentFilePath);
    const isWindows = currentOS === 'windows';
    const sep = isWindows ? '\\' : '/';
    const defaultOut = `${folder}${sep}${pathBaseName(currentFilePath).replace(/\.(nako3|nako)$/i, '')}${isWindows ? '.exe' : ''}`;

    const choice = await showGoBuildDialog('Go言語でビルド',
      `『${currentFileDisplayName}』をGo言語のソースに変換し、go buildでネイティブ実行ファイルにします。\n` +
      'ソースコードが見つからない場合は、実行ファイルと同じフォルダにGitHubから自動でダウンロードします（少し時間がかかります）。\n\n出力先のパス:',
      defaultOut);
    if (!choice) return;
    const { outPath, gui } = choice;

    setStatus('Go言語でビルド中...（初回はソースのダウンロードも行います）');
    menuItemGoBuild.disabled = true;
    const closeProgress = showProgressDialog('Go言語でビルド',
      gui ? 'GUIアプリをコンパイルしています。しばらくお待ちください…'
          : 'コンパイルしています。しばらくお待ちください…');
    try {
      const res = await runBuildJob(() => window.startBuildWithGo(currentFilePath, outPath, gui));
      // 結果アラートを出す前に進捗ダイアログを閉じる
      closeProgress();
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (data.ok) {
        setStatus(`ビルド完了: ${data.path}`);
        await showAlertDialog('ビルドしました',
          `${data.path}\nサイズ: ${formatBytes(data.size)}` +
          (gui ? '\n\nGUIアプリとしてビルドしました' : '') +
          (data.downloaded ? '\n\n(初回のため、なでしこ3 Go版のソースをダウンロードしました)' : ''));
        if (typeof window.revealInFinder === 'function') {
          window.revealInFinder(data.path);
        }
      } else {
        setStatus(`ビルドエラー: ${data.error}`);
        if (Array.isArray(data.missing) && data.missing.length > 0) {
          await showAlertDialog('必要な道具が足りません',
            '次の道具が見つかりませんでした:\n・' + data.missing.join('\n・'));
          await showAlertDialog('Go言語でビルドのヘルプ', await fetchGoBuildHelp());
        } else {
          await showAlertDialog('ビルドエラー', data.error || 'ビルドに失敗しました。');
        }
      }
    } catch (err) {
      // エラー表示より先に進捗を閉じる (変換フローと同じ理由)。
      closeProgress();
      console.error('ビルドエラー:', err);
      await showAlertDialog('ビルドエラー', `${err.message || err}`);
    } finally {
      closeProgress();
      menuItemGoBuild.disabled = false;
    }
  }

  menuItemBuildApp.addEventListener('click', buildAppFromCurrentFolder);
  menuItemGoBuild.addEventListener('click', buildWithGoFromCurrentFile);
  modalClose.addEventListener('click', closeModal);
  modalOverlay.addEventListener('click', (e) => {
    if (e.target === modalOverlay) closeModal();
  });

  // バイナリファイル表示から抜けるとき（ひな形・新規ファイルの読み込み時）に呼ぶ
  function clearBinaryState() {
    isBinaryFile = false;
    currentFileEncoding = 'UTF-8';
    editor.readOnly = false;
    editor.placeholder = defaultEditorPlaceholder;
  }

  // --- 変更検知と保存確認 ---
  // 拡張子に応じて色分け規則を切り替える（Markdown/HTML/JS/CSS。それ以外はなでしこ）
  function updateHighlightSyntax() {
    if (!highlighter || !highlighter.setSyntax || !window.LangSyntax) return;
    const ext = (/\.([^.\\/]+)$/.exec(currentFileDisplayName) || ['', ''])[1];
    highlighter.setSyntax(window.LangSyntax.forExtension(ext));
  }

  function updateFileTitleDisplay() {
    updateHighlightSyntax();
    document.querySelectorAll('#file-list .list-item').forEach(item => {
      item.classList.toggle('selected', !!currentFilePath && item.dataset.path === currentFilePath);
    });
    if (isBinaryFile) {
      activeFileName.textContent = `(編集不可) ${currentFileDisplayName}`;
      activeFileName.classList.remove('dirty');
      return;
    }
    const isModified = editor.value !== savedContent;
    if (isModified) {
      activeFileName.textContent = `(変更あり) ${currentFileDisplayName}`;
      activeFileName.classList.add('dirty');
    } else {
      activeFileName.textContent = currentFileDisplayName;
      activeFileName.classList.remove('dirty');
    }
  }

  async function confirmSaveIfDirty() {
    // バイナリファイルは編集できないので、保存確認なしで切り替えてよい
    if (isBinaryFile || editor.value === savedContent) {
      return true;
    }
    const action = await showSaveConfirmDialog(currentFileDisplayName);
    if (action === 'cancel') {
      return false;
    }
    if (action === 'save') {
      const saved = await saveFile();
      return saved;
    }
    if (action === 'discard') {
      return true;
    }
    return false;
  }

  // --- ひな形一覧の読み込みと絞り込み（#445） ---
  // ジャンルの正規タグ集合。サンプルの `### tags =` と合わせる。
  const templateGenres = [
    '文法', 'プログラミング学習', 'GUI', 'ダイアログ',
    '仕事自動化', 'ファイル', 'CUI', 'WEB', 'ゲーム',
  ];
  // 実行モードによる絞り込みが有効かどうか。「すべてのサンプル」で解除され、
  // 実行モードを変更すると再び有効になる。
  let templateModeFilterEnabled = true;

  async function loadTemplates() {
    if (typeof window.getTemplateList === 'function') {
      try {
        const res = await window.getTemplateList();
        allTemplates = typeof res === 'string' ? JSON.parse(res) : res;
      } catch (err) {
        console.error('ひな形読み込みエラー:', err);
      }
    }
    if (!Array.isArray(allTemplates)) allTemplates = [];
    renderTemplateGenreFilters();
    applyTemplateFilters();
  }

  // ジャンルのチェックボックスを正規タグ集合から作る。
  // 作り直しの前に付いていたチェックは保持する（一覧の再取得で消えないように）。
  function renderTemplateGenreFilters() {
    const checked = new Set(
      [...templateGenreFilters.querySelectorAll('input:checked')].map(input => input.value),
    );
    templateGenreFilters.innerHTML = '';
    templateGenres.forEach(genre => {
      const label = document.createElement('label');
      label.className = 'template-genre-filter';
      const checkbox = document.createElement('input');
      checkbox.type = 'checkbox';
      checkbox.value = genre;
      checkbox.checked = checked.has(genre);
      label.appendChild(checkbox);
      label.append(` ${genre}`);
      templateGenreFilters.appendChild(label);
    });
  }

  // 検索・ジャンル・実行モードの絞り込みを組み合わせて一覧を描き直す。
  function applyTemplateFilters() {
    const query = templateSearch.value.trim().toLowerCase();
    const selectedGenres = new Set(
      [...templateGenreFilters.querySelectorAll('input:checked')].map(input => input.value),
    );
    const currentMode = selectAppType.value;

    // ジャンルが選ばれていて検索ボックスが空のときは、実行モードの絞り込みを
    // 使わず、すべてのサンプルの中からそのジャンルを探す (#545)。
    // 状態から毎回決めるので、操作の順番やチェックを外した後でも結果が変わらない。
    const modeFilterActive =
      templateModeFilterEnabled && !(selectedGenres.size > 0 && query === '');

    templateModeNote.hidden = !modeFilterActive;
    if (modeFilterActive) {
      templateModeNote.textContent =
        `実行モード「${runModeLabels[currentMode] || currentMode}」で使えるひな形を表示中です（「すべてのサンプル」で解除）`;
    }

    const filtered = allTemplates.filter(t => {
      const tags = Array.isArray(t.tags) ? t.tags : [];
      const modes = Array.isArray(t.modes) ? t.modes : [];
      const matchesSearch = !query || [
        t.title, t.desc, t.category, ...tags,
      ].some(value => String(value || '').toLowerCase().includes(query));
      const matchesGenre =
        selectedGenres.size === 0 || tags.some(tag => selectedGenres.has(tag));
      // モード情報が無いひな形は、どのモードでも使えるとみなして表示する。
      const matchesMode =
        !modeFilterActive || modes.length === 0 || modes.includes(currentMode);
      return matchesSearch && matchesGenre && matchesMode;
    });
    renderTemplates(filtered);
  }

  function renderTemplates(list) {
    templateListElem.innerHTML = '';
    templateCount.textContent = `${list.length}件`;

    list.forEach(t => {
      const item = document.createElement('div');
      item.className = 'list-item';
      item.title = `クリックでエディタに読み込み: ${t.title}`;
      const tags = Array.isArray(t.tags) ? t.tags : [];
      const tagsHtml = tags.length > 0
        ? `<div class="template-tags">${tags.map(tag => `<span class="template-tag">${escapeHtml(tag)}</span>`).join('')}</div>`
        : '';

      item.innerHTML = `
        <div class="item-left">
          <span class="item-icon">📄</span>
          <div>
            <span class="item-name">${escapeHtml(t.title)}</span>
            <span class="item-desc">${escapeHtml(t.desc)}</span>
            ${tagsHtml}
          </div>
        </div>
        <span class="template-badge">${escapeHtml(t.category)}</span>
      `;

      item.addEventListener('click', async () => {
        if (!(await confirmSaveIfDirty())) return;
        clearBinaryState();
        editor.value = t.code;
        savedContent = t.code;
        currentFilePath = '';
        currentFileDisplayName = t.title;
        currentTemplateBaseName = (t.id || t.title).replace(/\.nako3$/i, '');
        updateFileTitleDisplay();
        updateLineNumbers();
        updateCharCount();
        updateCursorPos();
        const autoRunMode = applyAutoRunMode(t.code);
        const modeChanged = autoRunMode ? `（実行モードを「${runModeLabels[autoRunMode] || autoRunMode}」に切り替えました）` : '';
        setStatus(`ひな形「${t.title}」を読み込みました${modeChanged}`);
      });

      templateListElem.appendChild(item);
    });
  }

  templateSearch.addEventListener('input', applyTemplateFilters);
  templateGenreFilters.addEventListener('change', applyTemplateFilters);

  // 「すべてのサンプル」で検索・ジャンル・モードの絞り込みをすべて解除する。
  templateShowAll.addEventListener('click', () => {
    templateSearch.value = '';
    templateGenreFilters.querySelectorAll('input[type="checkbox"]').forEach(input => {
      input.checked = false;
    });
    templateModeFilterEnabled = false;
    applyTemplateFilters();
  });

  // --- 命令一覧の読み込みと検索 ---
  // source ごとの取得元。Go側のBindが無い場合（ブラウザで開いた場合）は
  // 同じ内容のJSONをfetchする。
  const commandSources = {
    gonako: { bind: 'getCommandList', json: 'command-list.json' },
    wnako: { bind: 'getWNakoCommandList', json: 'command-list-wnako.json' },
  };

  // fetchCommands は指定した種類の命令一覧を取ってくる（結果はキャッシュする）。
  async function fetchCommands(source) {
    if (commandCache[source]) return commandCache[source];
    const src = commandSources[source] || commandSources.gonako;
    let list = [];
    if (typeof window[src.bind] === 'function') {
      try {
        const res = await window[src.bind]();
        list = typeof res === 'string' ? JSON.parse(res) : res;
      } catch (err) {
        console.error('命令一覧の読み込みエラー:', err);
      }
    } else {
      try {
        const res = await fetch(src.json);
        list = await res.json();
      } catch (err) {}
    }
    if (!Array.isArray(list)) list = [];
    // マニュアルのページ名は基本的に「プラグイン名/命令名」（Go側と同じ規則）。
    // JSONを直接fetchした場合やdocUrlが無い場合はここで補う。
    list.forEach(cmd => {
      if (!cmd.docUrl) {
        const plugin = cmd.plugin || (source === 'gonako' ? 'gonako' : 'plugin_system');
        cmd.docUrl = 'https://nadesi.com/v3/doc/index.php?' + encodeURIComponent(`${plugin}/${cmd.name}`);
      }
    });
    commandCache[source] = list;
    return list;
  }

  // loadCommands は現在の cmdSource の一覧を取得して反映する。
  // 取得中に別の種類へ切り替えられていたら反映せず false を返す（呼び出し元が
  // 完了メッセージなどを出すかどうかの判断に使う）。
  async function loadCommands() {
    const source = cmdSource;
    const list = await fetchCommands(source);
    // 取得中に切り替えられていたら、古い取得結果は捨てる（切り替え競合対策）。
    if (source !== cmdSource) return false;
    if (list.length === 0) return false;
    allCommands = list;
    const query = cmdSearch.value.trim().toLowerCase();
    renderCommands(query ? filterCommands(query) : allCommands);
    // 命令名を色分けできるようにシンタックス定義へ登録し、エディタを塗り直す
    // （表示中の一覧に合わせるので、wnakoに切り替えると色分けもwnakoの命令になる）
    if (window.NakoSyntax) {
      window.NakoSyntax.setCommands(allCommands);
      if (highlighter) highlighter.setEnabled(true);
    }
    return true;
  }

  // 実行モードに合わせて命令一覧を切り替える。
  async function setCmdSource(source) {
    cmdSource = source === 'wnako' ? 'wnako' : 'gonako';
    expandedCmdGroups.clear();
    await loadCommands();
  }

  function hideDocPreview() {
    selectOutputTab('result');
    if (docPreview) {
      docPreview.style.display = 'none';
    }
    if (docFrame && docFrame.src && docFrame.src !== 'about:blank') {
      docFrame.src = 'about:blank';
    }
    if (output) {
      output.style.display = 'block';
    }
  }

  function createHelpField(label, value, className = '') {
    const field = document.createElement('div');
    field.className = `help-field${className ? ` ${className}` : ''}`;
    const fieldLabel = document.createElement('span');
    fieldLabel.className = 'help-field-label';
    fieldLabel.textContent = label;
    const fieldValue = document.createElement('span');
    fieldValue.className = 'help-field-value';
    fieldValue.textContent = value;
    field.append(fieldLabel, fieldValue);
    return field;
  }

  function createExternalHelpLink(url, label, className) {
    const link = document.createElement('a');
    link.href = url;
    link.target = '_blank';
    link.rel = 'noopener noreferrer';
    link.className = className;
    link.textContent = label;
    link.addEventListener('click', (e) => {
      e.preventDefault();
      openExternalLink(url);
    });
    return link;
  }

  // 命令の情報を下部パネルへHTMLカードとして表示する。
  function displayCommandHelp(cmd) {
    let josiText = '';
    if (cmd.josi && cmd.josi.length > 0) {
      josiText = cmd.josi.map(group => `[${group.join(', ')}]`).join(' ');
    } else {
      josiText = '（助詞なし）';
    }

    const template = cmd.template || cmd.name;
    const desc = cmd.desc || '（説明はありません）';
    const category = cmd.category || '基本';
    const sourceName = cmd.file ? `${cmd.file}${cmd.line ? `#${cmd.line}` : ''}` : 'ソースを表示';

    selectOutputTab('help');
    setOutputPanelOpen(true);

    commandHelp.style.display = 'grid';
    commandHelp.className = 'output has-content has-command-help';
    commandHelp.textContent = '';

    if (cmd.docUrl) {
      commandHelp.appendChild(createExternalHelpLink(cmd.docUrl, '→Webマニュアル', 'help-web-link'));
    }

    const card = document.createElement('article');
    card.className = 'help-card';

    const header = document.createElement('header');
    header.className = 'help-card-header';
    const headingGroup = document.createElement('div');
    const eyebrow = document.createElement('div');
    eyebrow.className = 'help-card-eyebrow';
    eyebrow.textContent = 'COMMAND REFERENCE';
    const heading = document.createElement('h3');
    heading.className = 'help-card-title';
    heading.textContent = cmd.name;
    if (cmd.yomi) {
      const yomi = document.createElement('span');
      yomi.className = 'help-card-yomi';
      yomi.textContent = cmd.yomi;
      heading.appendChild(yomi);
    }
    headingGroup.append(eyebrow, heading);
    const sourceBadge = document.createElement('span');
    sourceBadge.className = 'help-source-badge';
    sourceBadge.textContent = cmdSource === 'wnako' ? 'wnako' : 'gonako';
    header.append(headingGroup, sourceBadge);

    const grid = document.createElement('div');
    grid.className = 'help-grid';
    const syntaxField = createHelpField('構文', template, 'help-field-wide help-field-syntax');
    syntaxField.querySelector('.help-field-value').classList.add('help-code');
    grid.append(
      syntaxField,
      createHelpField('助詞', josiText),
      createHelpField('分類', cmd.plugin ? `${cmd.plugin} / ${category}` : category),
      createHelpField('説明', desc, 'help-field-wide help-field-description')
    );

    const footer = document.createElement('footer');
    footer.className = 'help-card-footer';
    if (cmd.url) {
      const sourceRow = document.createElement('div');
      sourceRow.className = 'help-source-row';
      const sourceLabel = document.createElement('span');
      sourceLabel.className = 'help-source-label';
      sourceLabel.textContent = 'ソース';
      sourceRow.append(sourceLabel, createExternalHelpLink(cmd.url, sourceName, 'help-source-link'));
      footer.appendChild(sourceRow);
    }
    const hint = document.createElement('span');
    hint.className = 'help-card-hint';
    hint.textContent = 'ダブルクリックまたはドラッグで構文を挿入';
    const insertButton = document.createElement('button');
    insertButton.type = 'button';
    insertButton.className = 'btn-sm help-insert-button';
    insertButton.textContent = '構文を挿入';
    insertButton.disabled = editor.readOnly;
    insertButton.addEventListener('click', () => {
      if (editor.readOnly) return;
      insertTextAtCursor(template, true);
      setStatus(`命令「${cmd.name}」の構文をエディタに挿入しました`);
    });
    syntaxField.appendChild(insertButton);
    footer.appendChild(hint);

    card.append(header, grid, footer);
    commandHelp.appendChild(card);
  }

  // openExternalLink は外部ブラウザでWebページを開く。
  // Go側のBindが無い場合（ブラウザで開いた場合）は window.open にフォールバックする。
  function openExternalLink(targetUrl) {
    if (typeof window.openExternalURL === 'function') {
      Promise.resolve(window.openExternalURL(targetUrl)).then((rawResult) => {
        const result = typeof rawResult === 'string' ? JSON.parse(rawResult) : rawResult;
        if (!result || result.ok !== true) {
          const detail = result && result.error ? `: ${result.error}` : '';
          setStatus(`外部ブラウザを開けませんでした${detail}`);
        }
      }).catch((err) => {
        const detail = err && err.message ? `: ${err.message}` : '';
        setStatus(`外部ブラウザを開けませんでした${detail}`);
      });
    } else {
      window.open(targetUrl, '_blank');
    }
  }

  function createCmdItem(cmd) {
    const item = document.createElement('div');
    item.className = 'list-item';
    item.draggable = true;
    item.title = `クリック: 使い方を表示 / ダブルクリックまたはドラッグ: 構文を挿入 (${cmd.name})`;

    let josiText = '';
    if (cmd.josi && cmd.josi.length > 0) {
      josiText = cmd.josi.map(group => group[0]).join(' / ');
    }

    item.innerHTML = `
      <div class="item-left">
        <span class="item-name">${escapeHtml(cmd.name)}</span>
      </div>
      ${josiText ? `<span class="cmd-item-josi">${escapeHtml(josiText)}</span>` : ''}
    `;

    item.addEventListener('click', () => {
      document.querySelectorAll('#cmd-list .list-item').forEach(el => el.classList.remove('selected'));
      item.classList.add('selected');
      displayCommandHelp(cmd);
      setStatus(`命令「${cmd.name}」の使い方を表示しました (ダブルクリックまたはDnDで挿入)`);
    });

    item.addEventListener('dblclick', (e) => {
      e.preventDefault();
      const template = cmd.template || cmd.name;
      insertTextAtCursor(template, true);
      displayCommandHelp(cmd);
      setStatus(`命令「${cmd.name}」の構文をエディタに挿入しました`);
    });

    item.addEventListener('dragstart', (e) => {
      const template = cmd.template || cmd.name;
      e.dataTransfer.setData('text/plain', template);
      e.dataTransfer.setData('application/json', JSON.stringify(cmd));
      e.dataTransfer.effectAllowed = 'copy';
    });

    return item;
  }

  function renderCommandsFlat(commands) {
    const sorted = [...commands].sort((a, b) => a.name.localeCompare(b.name, 'ja'));
    sorted.forEach(cmd => cmdList.appendChild(createCmdItem(cmd)));
  }

  function renderCommandsGrouped(commands) {
    const groups = new Map();
    commands.forEach(cmd => {
      const category = cmd.category || 'その他';
      if (!groups.has(category)) groups.set(category, []);
      groups.get(category).push(cmd);
    });

    const groupNames = [...groups.keys()].sort((a, b) => a.localeCompare(b, 'ja'));

    const isSearching = cmdSearch.value.trim() !== '';
    groupNames.forEach(groupName => {
      const items = groups.get(groupName).sort((a, b) => a.name.localeCompare(b.name, 'ja'));
      const collapsed = !isSearching && !expandedCmdGroups.has(groupName);

      const groupEl = document.createElement('div');
      groupEl.className = 'cmd-group' + (collapsed ? ' collapsed' : '');

      const header = document.createElement('div');
      header.className = 'cmd-group-header';
      header.innerHTML = `
        <span class="cmd-group-toggle" aria-hidden="true"></span>
        <span class="cmd-group-name">${escapeHtml(groupName)}</span>
        <span class="cmd-group-count">${items.length}件</span>
      `;
      header.addEventListener('click', () => {
        // 検索結果は常に見える状態を保つ。
        if (isSearching) return;
        if (groupEl.classList.contains('collapsed')) {
          expandedCmdGroups.add(groupName);
        } else {
          expandedCmdGroups.delete(groupName);
        }
        groupEl.classList.toggle('collapsed');
      });

      const itemsEl = document.createElement('div');
      itemsEl.className = 'cmd-group-items';
      items.forEach(cmd => itemsEl.appendChild(createCmdItem(cmd)));

      groupEl.appendChild(header);
      groupEl.appendChild(itemsEl);
      cmdList.appendChild(groupEl);
    });
  }

  function renderCommands(commands) {
    cmdList.innerHTML = '';
    cmdCount.textContent = `${commands.length}件`;

    // 表示順の設定を保ちつつ、完全一致の命令だけを先頭へ取り出す。
    const query = cmdSearch.value.trim().toLowerCase();
    const exactMatches = query ? commands.filter(cmd => cmd.name.toLowerCase() === query) : [];
    exactMatches.forEach(cmd => cmdList.appendChild(createCmdItem(cmd)));
    const remaining = commands.filter(cmd => !exactMatches.includes(cmd));
    if (cmdSortMode === 'group') {
      renderCommandsGrouped(remaining);
    } else {
      renderCommandsFlat(remaining);
    }
  }

  function setCmdSortMode(mode) {
    if (mode === 'group') expandedCmdGroups.clear();
    cmdSortMode = mode;
    localStorage.setItem('gonako-cmd-sort-mode', mode);
    cmdSortGroupBtn.classList.toggle('active', mode === 'group');
    cmdSortNameBtn.classList.toggle('active', mode === 'name');
    const query = cmdSearch.value.trim().toLowerCase();
    renderCommands(query ? filterCommands(query) : allCommands);
  }

  function filterCommands(query) {
    return allCommands.filter(c => {
      if (c.name.toLowerCase().includes(query)) return true;
      if (c.desc && c.desc.toLowerCase().includes(query)) return true;
      if (c.category && c.category.toLowerCase().includes(query)) return true;
      if (c.yomi && c.yomi.toLowerCase().includes(query)) return true;
      if (c.josi && c.josi.some(group => group.some(j => j.toLowerCase().includes(query)))) return true;
      return false;
    });
  }

  cmdSortGroupBtn.addEventListener('click', () => setCmdSortMode('group'));
  cmdSortNameBtn.addEventListener('click', () => setCmdSortMode('name'));
  setCmdSortMode(cmdSortMode);

  cmdSearch.addEventListener('input', () => {
    const query = cmdSearch.value.trim().toLowerCase();
    cmdSearchClear.hidden = !query;
    renderCommands(query ? filterCommands(query) : allCommands);
  });

  cmdSearchClear.addEventListener('click', () => {
    cmdSearch.value = '';
    cmdSearchClear.hidden = true;
    renderCommands(allCommands);
    cmdSearch.focus();
  });

  // --- エディタへのドラッグ＆ドロップ対応 ---
  editor.addEventListener('dragover', (e) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = 'copy';
    editor.classList.add('drag-over');
  });

  editor.addEventListener('dragleave', () => {
    editor.classList.remove('drag-over');
  });

  editor.addEventListener('drop', (e) => {
    e.preventDefault();
    editor.classList.remove('drag-over');

    const text = e.dataTransfer.getData('text/plain');
    const jsonStr = e.dataTransfer.getData('application/json');

    if (jsonStr) {
      try {
        const cmd = JSON.parse(jsonStr);
        displayCommandHelp(cmd);
      } catch (err) {}
    }

    if (text) {
      insertTextAtCursor(text, true);
      setStatus(`構文「${text}」を挿入しました`);
    }
  });

  // --- ファイルブラウザ・コンテキストメニュー処理 ---
  function openContextMenu(x, y, file) {
    selectedContextFile = file;
    menuOpenEditor.textContent = file.isDir ? '📁 フォルダを開く' : '📝 エディタで開く';
    fileContextMenu.style.left = `${Math.min(x, window.innerWidth - 180)}px`;
    fileContextMenu.style.top = `${Math.min(y, window.innerHeight - 210)}px`;
    fileContextMenu.style.display = 'block';
  }

  function closeContextMenu() {
    if (fileContextMenu) fileContextMenu.style.display = 'none';
    selectedContextFile = null;
  }

  menuOpenEditor.addEventListener('click', async () => {
    // 非同期処理中にメニューが閉じても、操作開始時の対象を維持する (#354)。
    const target = selectedContextFile;
    if (!target) return;
    closeContextMenu();
    if (target.isDir) {
      loadDirectory(target.path);
      return;
    }
    if (!(await confirmSaveIfDirty())) return;
    openFile(target.path, target.name);
  });

  menuRevealFinder.addEventListener('click', async () => {
    const target = selectedContextFile;
    if (!target || typeof window.revealInFinder !== 'function') return;
    closeContextMenu();
    try {
      await window.revealInFinder(target.path);
      setStatus(`ファイルを表示しました: ${target.name}`);
    } catch (err) {
      console.error('Finder表示エラー:', err);
    }
  });

  async function copyFilePath(relative) {
    if (!selectedContextFile) return;
    let value = selectedContextFile.path;
    closeContextMenu();
    try {
      if (relative) {
        const base = currentFilePath ? pathDirName(currentFilePath) : currentDirPath;
        value = await window.relativeFilePath(base, value);
      }
      if (typeof window.writeClipboardText === 'function') {
        await window.writeClipboardText(value);
      } else {
        await navigator.clipboard.writeText(value);
      }
      setStatus(`パスをコピーしました: ${value}`);
    } catch (err) { await showAlertDialog('コピーできません', err.message || String(err)); }
  }
  menuCopyPath.addEventListener('click', () => copyFilePath(false));
  menuCopyRelativePath.addEventListener('click', () => copyFilePath(true));
  menuRenameFile.addEventListener('click', async () => {
    if (!selectedContextFile) return;
    const oldFile = selectedContextFile;
    const name = await showPromptDialog('名前を変更', '新しい名前を入力してください:', oldFile.name, '変更');
    if (!name || name.trim() === oldFile.name) { closeContextMenu(); return; }
    try {
      const raw = await window.renameFile(oldFile.path, name);
      const res = typeof raw === 'string' ? JSON.parse(raw) : raw;
      if (!res.ok) throw new Error(res.error);
      const isInside = oldFile.isDir && (currentFilePath.startsWith(oldFile.path + '/') || currentFilePath.startsWith(oldFile.path + '\\'));
      if (currentFilePath === oldFile.path || isInside) {
        currentFilePath = res.path + currentFilePath.slice(oldFile.path.length);
        currentFileDisplayName = pathBaseName(currentFilePath);
        activeFileName.title = currentFilePath;
        updateFileTitleDisplay();
      }
      closeContextMenu();
      await loadDirectory(currentDirPath);
      setStatus(`名前を変更しました: ${pathBaseName(res.path)}`);
    } catch (err) { closeContextMenu(); await showAlertDialog('変更エラー', err.message || String(err)); }
  });
  menuDeleteFile.addEventListener('click', async () => {
    if (!selectedContextFile) return;
    const target = selectedContextFile;
    const contentsWarning = target.isDir ? '\nフォルダ内のすべてのファイルも削除されます。' : '';
    if (!(await showConfirmDialog('削除の確認', `「${target.name}」を削除しますか？${contentsWarning}\nこの操作は元に戻せません。`, '削除'))) { closeContextMenu(); return; }
    try {
      const raw = await window.deleteFile(target.path);
      const res = typeof raw === 'string' ? JSON.parse(raw) : raw;
      if (!res.ok) throw new Error(res.error);
      const isInside = target.isDir && (currentFilePath.startsWith(target.path + '/') || currentFilePath.startsWith(target.path + '\\'));
      if (currentFilePath === target.path || isInside) {
        currentFilePath = '';
        currentFileDisplayName = '新規プログラム.nako3';
        activeFileName.title = '';
        savedContent = '';
        updateFileTitleDisplay();
      }
      closeContextMenu();
      await loadDirectory(currentDirPath);
      setStatus(`削除しました: ${target.name}`);
    } catch (err) { closeContextMenu(); await showAlertDialog('削除エラー', err.message || String(err)); }
  });

  async function loadDirectory(dirPath) {
    if (typeof window.listFiles !== 'function') {
      fileList.innerHTML = '<div class="list-item"><span class="item-name">（ファイル一覧取得不可）</span></div>';
      return;
    }
    isLoadingFileList = true;
    try {
      fileList.innerHTML = '<div class="list-item"><span class="item-name">読み込み中...</span></div>';
      const res = await window.listFiles(dirPath);
      const data = typeof res === 'string' ? JSON.parse(res) : res;

      if (data.error) {
        fileList.innerHTML = `<div class="list-item" style="color:var(--accent-pink);"><span class="item-name">エラー: ${escapeHtml(data.error)}</span></div>`;
        return;
      }

      currentDirPath = data.currentDir;
      parentDirPath = data.parentDir;
      currentDirDisplay.textContent = currentDirPath;
      currentDirDisplay.title = currentDirPath;
      hasLoadedFileList = true;

      fileList.innerHTML = '';
      if (!data.items || data.items.length === 0) {
        fileList.innerHTML = '<div class="list-item"><span class="item-name" style="color:var(--text-muted);">（ファイルがありません）</span></div>';
        return;
      }

      data.items.forEach(file => {
        const item = document.createElement('div');
        item.className = 'list-item';
        item.dataset.path = file.path;
        if (currentFilePath && file.path === currentFilePath) item.classList.add('selected');
        const icon = file.isDir ? '📁' : (file.name.endsWith('.nako3') ? '🌸' : '📄');

        item.innerHTML = `
          <div class="item-left">
            <span class="item-icon">${icon}</span>
            <span class="item-name">${escapeHtml(file.name)}</span>
          </div>
          <div class="item-right">
            <span class="file-item-ext">${file.isDir ? 'フォルダ' : formatBytes(file.size)}</span>
          </div>
        `;

        item.addEventListener('click', async () => {
          if (file.isDir) {
            loadDirectory(file.path);
          } else {
            if (!(await confirmSaveIfDirty())) return;
            openFile(file.path, file.name);
          }
        });

        item.addEventListener('contextmenu', (e) => {
          e.preventDefault();
          e.stopPropagation();
          openContextMenu(e.clientX, e.clientY, file);
        });

        fileList.appendChild(item);
      });
    } catch (err) {
      console.error('ファイル一覧エラー:', err);
    } finally {
      isLoadingFileList = false;
    }
  }

  btnFileUp.addEventListener('click', () => {
    if (parentDirPath && parentDirPath !== currentDirPath) {
      loadDirectory(parentDirPath);
    }
  });

  btnFileRefresh.addEventListener('click', () => {
    loadDirectory(currentDirPath || defaultDirPath || desktopDirPath || homeDirPath || '$DESKTOP');
  });

  btnOpenFolder.addEventListener('click', async () => {
    if (typeof window.revealInFinder !== 'function') {
      await showAlertDialog('エラー', 'フォルダを開く機能が利用できません');
      return;
    }
    const folderPath = currentDirPath || defaultDirPath || desktopDirPath || homeDirPath;
    if (!folderPath) return;
    try {
      const res = await window.revealInFinder(folderPath);
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (data.ok) {
        setStatus(`フォルダを開きました: ${folderPath}`);
      } else if (data.error) {
        await showAlertDialog('フォルダを開けません', data.error);
      }
    } catch (err) {
      console.error('フォルダを開く際のエラー:', err);
    }
  });

  btnOpenTerminal.addEventListener('click', async () => {
    if (typeof window.openTerminal !== 'function') {
      await showAlertDialog('エラー', 'ターミナルを開く機能が利用できません');
      return;
    }
    const folderPath = currentDirPath || defaultDirPath || desktopDirPath || homeDirPath;
    if (!folderPath) return;
    try {
      const res = await window.openTerminal(folderPath);
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (data.ok) {
        setStatus(`ターミナルを開きました: ${folderPath}`);
      } else if (data.error) {
        await showAlertDialog('ターミナルを開けません', data.error);
      }
    } catch (err) {
      console.error('ターミナルを開く際のエラー:', err);
    }
  });

  btnNewFolder.addEventListener('click', async () => {
    if (typeof window.createNewFolder !== 'function') {
      await showAlertDialog('エラー', '新規フォルダ作成機能が利用できません');
      return;
    }
    const name = await showPromptDialog(
      '新規フォルダ', '作成するフォルダ名を入力してください:', '新規フォルダ', '作成'
    );
    if (!name) return;
    try {
      const res = await window.createNewFolder(
        currentDirPath || defaultDirPath || desktopDirPath || homeDirPath, name
      );
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (data.ok) {
        let statusMsg = `新規フォルダ「${name}」を作成しました`;
        if (typeof window.createAIProject === 'function') {
          try {
            const aiRes = await window.createAIProject(data.path);
            const aiData = typeof aiRes === 'string' ? JSON.parse(aiRes) : aiRes;
            if (aiData.ok) {
              statusMsg += '（AGENTS.mdも用意しました）';
            }
          } catch (err) {
            console.error('AI用の雛形の自動作成エラー:', err);
          }
        }
        await loadDirectory(currentDirPath || pathDirName(data.path));
        setStatus(statusMsg);
      } else {
        await showAlertDialog('作成エラー', `新規フォルダを作成できませんでした: ${data.error}`);
      }
    } catch (err) {
      console.error('新規フォルダ作成エラー:', err);
    }
  });

  btnNewFile.addEventListener('click', async () => {
    if (!(await confirmSaveIfDirty())) return;
    const name = await showPromptDialog('新規ファイル', '作成するファイル名を入力してください:', '新規ファイル.nako3', '作成');
    if (!name) return;
    try {
      const raw = await window.createNewFile(currentDirPath || defaultDirPath || desktopDirPath || homeDirPath, name);
      const res = typeof raw === 'string' ? JSON.parse(raw) : raw;
      if (!res.ok) throw new Error(res.error);
      await loadDirectory(currentDirPath || pathDirName(res.path));
      await openFile(res.path, pathBaseName(res.path));
      setStatus(`新規ファイルを作成しました: ${pathBaseName(res.path)}`);
    } catch (err) { await showAlertDialog('作成エラー', err.message || String(err)); }
  });

  async function newFile() {
    closeHamburger();
    closeNewMenu();
    if (!(await confirmSaveIfDirty())) return;
    clearBinaryState();
    editor.value = `// なでしこ3 プログラム\n「こんにちは」と表示。\n`;
    savedContent = editor.value;
    currentFilePath = '';
    currentFileDisplayName = '新規プログラム.nako3';
    currentTemplateBaseName = '';
    activeFileName.title = '';
    updateFileTitleDisplay();
    updateLineNumbers();
    updateCharCount();
    updateCursorPos();
    editor.focus();
    setStatus('新規ファイルを作成しました');
  }

  async function newProject() {
    closeNewMenu();
    if (typeof window.createNewFolder !== 'function' || typeof window.createAIProject !== 'function') {
      await showAlertDialog('作成できません', 'この機能は gonako-gui 上でのみ使えます。');
      return;
    }
    if (!(await confirmSaveIfDirty())) return;

    const name = await showPromptDialog(
      '新規プロジェクト', 'プロジェクト用のフォルダ名を入力してください:', '新規プロジェクト', '作成'
    );
    if (!name) return;

    try {
      const res = await window.createNewFolder(
        '$DOCUMENTS', name
      );
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (!data.ok) {
        await showAlertDialog('作成エラー', `新規プロジェクトを作成できませんでした: ${data.error}`);
        return;
      }

      let statusMsg = `新規プロジェクト「${name}」を作成しました`;
      try {
        const aiRes = await window.createAIProject(data.path);
        const aiData = typeof aiRes === 'string' ? JSON.parse(aiRes) : aiRes;
        if (aiData.ok) {
          statusMsg += '（AGENTS.mdも用意しました）';
        }
      } catch (err) {
        console.error('AI用の雛形の自動作成エラー:', err);
      }

      clearBinaryState();
      const mainProgram = `// なでしこ3 プログラム\n「こんにちは」と表示。\n`;
      editor.value = mainProgram;
      savedContent = editor.value;
      currentFilePath = '';
      currentFileDisplayName = '新規プログラム.nako3';
      currentTemplateBaseName = '';
      activeFileName.title = '';

      let mainFileError = '';
      if (typeof window.createProjectMainFile === 'function') {
        try {
          const mainRes = await window.createProjectMainFile(data.path);
          const mainData = typeof mainRes === 'string' ? JSON.parse(mainRes) : mainRes;
          if (mainData.ok) {
            currentFilePath = mainData.path;
            currentFileDisplayName = 'main.nako3';
            activeFileName.title = mainData.path;
            statusMsg += '（main.nako3も作成しました）';
          } else {
            mainFileError = mainData.error || 'main.nako3を作成できませんでした';
          }
        } catch (err) {
          mainFileError = err.message || String(err);
        }
        if (mainFileError) {
          console.error('main.nako3の自動作成エラー:', mainFileError);
          statusMsg += `（main.nako3は未作成: ${mainFileError}）`;
        }
      }

      updateFileTitleDisplay();
      updateLineNumbers();
      updateCharCount();
      updateCursorPos();

      activateTab(tabBtnFile, tabContentFile);
      toggleSidebar(false);
      await loadDirectory(data.path);
      setStatus(statusMsg);
      if (mainFileError) {
        await showAlertDialog(
          'main.nako3を作成できませんでした',
          `${mainFileError}\n\nエディタの内容はまだ保存されていません。「保存」で保存先を選んでください。`
        );
      }
    } catch (err) {
      console.error('新規プロジェクト作成エラー:', err);
      await showAlertDialog('作成エラー', `${err.message || err}`);
    }
  }

  if (menuItemNewFile) menuItemNewFile.addEventListener('click', newFile);
  if (menuItemNewProject) menuItemNewProject.addEventListener('click', newProject);

  async function openFileDialogAction() {
    closeHamburger();
    if (!(await confirmSaveIfDirty())) return;
    if (typeof window.showOpenFileDialog === 'function') {
      try {
        const baseDir = currentFilePath ? pathDirName(currentFilePath) : (defaultDirPath || desktopDirPath || homeDirPath);
        const res = await window.showOpenFileDialog(baseDir);
        const data = typeof res === 'string' ? JSON.parse(res) : res;
        if (data.ok) {
          if (data.canceled || !data.path) {
            return;
          }
          await openFile(data.path, pathBaseName(data.path));
          await loadDirectory(pathDirName(data.path));
          return;
        } else if (data.error) {
          console.error('OSダイアログエラー:', data.error);
          setStatus(`ダイアログエラー: ${data.error}`);
        }
      } catch (err) {
        console.error('OSダイアログ呼び出しエラー:', err);
      }
    }
    // フォールバック: ファイルタブに切り替え
    activateTab(tabBtnFile, tabContentFile);
    toggleSidebar(false);
  }

  async function openFile(filePath, fileName) {
    if (typeof window.readFile !== 'function') return;
    try {
      setStatus(`ファイル読み込み中: ${fileName}...`);
      const res = await window.readFile(filePath);
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (data.ok) {
        // PNGなどのバイナリは編集させず、読み取り専用で開く
        isBinaryFile = !!data.isBinary;
        editor.value = data.content || '';
        editor.readOnly = isBinaryFile;
        editor.placeholder = isBinaryFile
          ? `「${fileName}」はバイナリファイルのため表示・編集できません。`
          : defaultEditorPlaceholder;
        savedContent = editor.value;
        currentFilePath = filePath;
        currentFileDisplayName = fileName;
        currentFileEncoding = data.encoding === 'Shift_JIS' || data.encoding === 'EUC-JP' ? data.encoding : 'UTF-8';
        currentTemplateBaseName = '';
        activeFileName.title = filePath;
        updateFileTitleDisplay();
        updateLineNumbers();
        updateCharCount();
        updateCursorPos();
        if (isBinaryFile) {
          setStatus(`バイナリファイルのため編集できません: ${fileName}`);
        } else {
          const autoRunMode = applyAutoRunMode(editor.value);
          // Shift_JIS/EUC-JPは確認なしでUTF-8へ変換し、保存時は元の文字コードへ戻す
          const conversion = data.converted ? ` (${data.encoding}から変換。保存時は${data.encoding}形式を維持します)` : '';
          const modeChanged = autoRunMode ? `（実行モードを「${runModeLabels[autoRunMode] || autoRunMode}」に切り替えました）` : '';
          setStatus(`開きました: ${fileName}${conversion}${modeChanged}`);
        }
      } else {
        await showAlertDialog('エラー', `ファイルを開けませんでした: ${data.error}`);
        setStatus(`エラー: ${data.error}`);
      }
    } catch (err) {
      console.error('ファイルオープンエラー:', err);
    }
  }

  async function saveFileAs() {
    if (isBinaryFile) return false;
    closeHamburger();

    const baseDir = currentFilePath ? pathDirName(currentFilePath) : (defaultDirPath || desktopDirPath || homeDirPath);
    let defaultName = currentFileDisplayName || '新規プログラム.nako3';
    if (defaultName.startsWith('(変更あり) ')) {
      defaultName = defaultName.replace('(変更あり) ', '');
    } else if (defaultName.startsWith('(編集不可) ')) {
      defaultName = defaultName.replace('(編集不可) ', '');
    }

    let targetPath = '';
    if (typeof window.showSaveFileDialog === 'function') {
      try {
        const res = await window.showSaveFileDialog(baseDir, defaultName);
        const data = typeof res === 'string' ? JSON.parse(res) : res;
        if (data.ok) {
          if (data.canceled || !data.path) {
            return false;
          }
          targetPath = data.path;
        } else if (data.error) {
          console.error('OSダイアログ保存エラー:', data.error);
        }
      } catch (err) {
        console.error('OSダイアログ呼び出しエラー:', err);
      }
    }

    if (!targetPath) {
      // フォールバック: Webプロンプトダイアログ
      const name = await showPromptDialog('名前を付けて保存', '保存するファイル名を入力してください:', defaultName);
      if (!name) return false;
      targetPath = baseDir + '/' + name;
    }

    return await doSaveToPath(targetPath);
  }

  async function saveFile() {
    if (isBinaryFile) return false;
    closeHamburger();
    if (!currentFilePath) {
      return await saveFileAs();
    }
    return await doSaveToPath(currentFilePath);
  }

  async function doSaveToPath(targetPath) {
    if (typeof window.saveFile !== 'function') return false;
    try {
      const fileName = pathBaseName(targetPath);
      setStatus(`保存中: ${fileName}...`);
      // 保存要求時のエディタ内容をキャプチャ（応答待ち中の再編集と区別するため）
      const contentToSave = editor.value;
      const res = await window.saveFile(targetPath, contentToSave, currentFileEncoding);
      const data = typeof res === 'string' ? JSON.parse(res) : res;
      if (data.ok) {
        // 実際に保存した内容を保存済みとして記録（応答待ち中の再編集は未保存扱い）
        savedContent = contentToSave;
        currentFilePath = targetPath;
        currentFileDisplayName = fileName;
        currentTemplateBaseName = '';
        activeFileName.title = currentFilePath;
        updateFileTitleDisplay();
        setStatus(`保存完了: ${fileName} (${currentFileEncoding})`);
        if (tabContentFile && tabContentFile.classList.contains('active')) {
          loadDirectory(currentDirPath || pathDirName(targetPath));
        }
        return true;
      } else {
        await showAlertDialog('保存エラー', `保存に失敗しました: ${data.error}`);
        setStatus(`保存エラー: ${data.error}`);
        return false;
      }
    } catch (err) {
      console.error('保存エラー:', err);
      await showAlertDialog('システムエラー', `保存エラー: ${err.message || err}`);
      return false;
    }
  }

  if (btnOpen) btnOpen.addEventListener('click', openFileDialogAction);
  if (btnSave) btnSave.addEventListener('click', saveFile);
  if (menuItemNew) menuItemNew.addEventListener('click', newFile);
  if (menuItemOpen) menuItemOpen.addEventListener('click', openFileDialogAction);
  if (menuItemSave) menuItemSave.addEventListener('click', saveFile);
  if (menuItemSaveAs) menuItemSaveAs.addEventListener('click', saveFileAs);

  // --- エディタ操作 ---
  // エディタの表示（行番号と色分け）を更新する。
  // editor.value を書き換えたところは必ずここを通す。
  function updateLineNumbers() {
    const lines = editor.value.split('\n').length;
    let numbers = '';
    for (let i = 1; i <= lines; i++) {
      numbers += i + '\n';
    }
    lineNumbers.textContent = numbers;
    if (highlighter) highlighter.refresh();
  }

  function updateCharCount() {
    charCount.textContent = `${editor.value.length} 文字 / ${editor.value.split('\n').length} 行`;
  }

  function updateCursorPos() {
    const text = editor.value.substring(0, editor.selectionStart);
    const lines = text.split('\n');
    const row = lines.length;
    const col = lines[lines.length - 1].length + 1;
    cursorPos.textContent = `行: ${row}, 列: ${col}`;
  }

  function insertTextAtCursor(text, selectPlaceholder = false) {
    if (editor.readOnly) return;
    const start = editor.selectionStart;
    const end = editor.selectionEnd;
    editor.value = editor.value.substring(0, start) + text + editor.value.substring(end);
    // 命令の引数をすぐ入力できるよう、最初のプレースホルダー全体を選ぶ。
    const placeholder = selectPlaceholder ? /【[^】]+】/.exec(text) : null;
    editor.selectionStart = placeholder ? start + placeholder.index : start + text.length;
    editor.selectionEnd = placeholder ? editor.selectionStart + placeholder[0].length : start + text.length;
    editor.focus();
    updateFileTitleDisplay();
    updateLineNumbers();
    updateCharCount();
    updateCursorPos();
  }

  editor.addEventListener('input', () => {
    updateFileTitleDisplay();
    updateLineNumbers();
    updateCharCount();
  });

  editor.addEventListener('scroll', () => {
    lineNumbers.scrollTop = editor.scrollTop;
  });

  editor.addEventListener('keyup', updateCursorPos);
  editor.addEventListener('click', updateCursorPos);

  // グローバルおよびエディタのキーボードショートカット対応
  window.addEventListener('keydown', (e) => {
    const isCmdOrCtrl = e.ctrlKey || e.metaKey;
    const activeEl = document.activeElement;
    const isInput = activeEl && (activeEl.tagName === 'INPUT' || activeEl.tagName === 'TEXTAREA');

    // Ctrl+N / Cmd+N で新規作成
    if (isCmdOrCtrl && !e.shiftKey && (e.key === 'n' || e.key === 'N')) {
      e.preventDefault();
      newFile();
      return;
    }
    // Ctrl+O / Cmd+O でファイルを開く
    if (isCmdOrCtrl && !e.shiftKey && (e.key === 'o' || e.key === 'O')) {
      e.preventDefault();
      openFileDialogAction();
      return;
    }
    // Ctrl+S / Cmd+S で保存 (Shift付きなら名前を付けて保存)
    if (isCmdOrCtrl && (e.key === 's' || e.key === 'S')) {
      e.preventDefault();
      if (e.shiftKey) {
        saveFileAs();
      } else {
        saveFile();
      }
      return;
    }
    // Ctrl+B / Cmd+B でサイドバー切り替え
    if (isCmdOrCtrl && !e.shiftKey && (e.key === 'b' || e.key === 'B')) {
      e.preventDefault();
      toggleSidebar();
      return;
    }
    // F5 で実行
    if (e.key === 'F5') {
      e.preventDefault();
      runCode();
      return;
    }
    // Ctrl+R / Cmd+R で実行
    if (isCmdOrCtrl && (e.key === 'r' || e.key === 'R')) {
      e.preventDefault();
      runCode();
      return;
    }
    // Ctrl+Enter / Cmd+Enter で実行
    if (isCmdOrCtrl && e.key === 'Enter') {
      e.preventDefault();
      runCode();
      return;
    }
    // Ctrl+L でログ消去
    if (isCmdOrCtrl && (e.key === 'l' || e.key === 'L')) {
      e.preventDefault();
      btnClearLog.click();
      return;
    }
    // Esc でモーダル・コンテキストメニューを閉じる
    if (e.key === 'Escape') {
      closeModal();
      closeHamburger();
      closeContextMenu();
      return;
    }

    // [Cmd]+[A] / [Ctrl]+[A] --- 全選択
    if (isCmdOrCtrl && (e.key === 'a' || e.key === 'A')) {
      if (isInput) {
        e.preventDefault();
        activeEl.select();
      } else {
        e.preventDefault();
        editor.focus();
        editor.select();
      }
      return;
    }

    // メインエディタおよび命令検索欄などのinput/textarea全般のコピー・切り取り・貼り付け。
    // WKWebViewの標準編集ショートカットが届かない起動形態があるため、
    // Go側のOSクリップボード橋渡しがある場合だけ標準動作を置き換える。
    if (isCmdOrCtrl && isInput && !e.shiftKey && !e.altKey) {
      const key = e.key.toLowerCase();
      if ((key === 'c' || key === 'x') && typeof window.writeClipboardText === 'function') {
        const start = activeEl.selectionStart;
        const end = activeEl.selectionEnd;
        if (start !== end) {
          e.preventDefault();
          const selectedText = activeEl.value.substring(start, end);
          void window.writeClipboardText(selectedText).then(() => {
            if (key === 'x') {
              activeEl.setRangeText('', start, end, 'end');
              activeEl.dispatchEvent(new Event('input', { bubbles: true }));
              if (activeEl === editor) updateCursorPos();
              setStatus('選択範囲を切り取りました');
            } else {
              setStatus('選択範囲をコピーしました');
            }
          }).catch(err => setStatus(`クリップボードエラー: ${err.message || err}`));
        }
        return;
      }
      if (key === 'v' && typeof window.readClipboardText === 'function') {
        e.preventDefault();
        const start = activeEl.selectionStart;
        const end = activeEl.selectionEnd;
        void window.readClipboardText().then(text => {
          activeEl.setRangeText(String(text ?? ''), start, end, 'end');
          activeEl.dispatchEvent(new Event('input', { bubbles: true }));
          if (activeEl === editor) updateCursorPos();
          setStatus('クリップボードから貼り付けました');
        }).catch(err => setStatus(`クリップボードエラー: ${err.message || err}`));
        return;
      }
    }
  });

  editor.addEventListener('keydown', (e) => {
    if (e.key === 'Tab') {
      e.preventDefault();
      insertTextAtCursor('\t');
    }
  });

  // 実行ボタン
  btnRun.addEventListener('click', runCode);
  btnSyntaxCheck.addEventListener('click', checkSyntax);
  menuItemFormat.addEventListener('click', () => {
    closeHamburger();
    formatCode(false);
  });
  menuItemFormatColon.addEventListener('click', () => {
    closeHamburger();
    formatCode(true);
  });

  // ログクリア
  btnClearLog.addEventListener('click', () => {
    output.textContent = '';
    output.className = 'output';
    windowPreview.innerHTML = '';
    guiElements.clear();
    windowPreview.style.display = 'none';
    hideDocPreview();
    execStatus.textContent = '待機中';
    execStatus.className = 'status-indicator';
    setStatus('ログを消去しました');
  });

  // ログコピー
  btnCopyLog.addEventListener('click', () => {
    navigator.clipboard.writeText(output.textContent).then(() => {
      // アイコンを残したまま、コピー結果のラベルだけを更新する。
      copyLogLabel.textContent = 'コピー完了!';
      setTimeout(() => {
        copyLogLabel.textContent = 'コピー';
      }, 1500);
    });
  });

  // --- なでしこプログラム実行処理 ---
  // 入力欄の現在値を { ハンドル: {value, checked?} } で集める。checked は
  // checkbox・radio のときだけ付け、未選択(false)も必ず送る。value だけだと
  // 未選択でも "on" 等が残り、選択済みと区別できない (#355)。
  function collectGUIValues() {
    const values = {};
    windowPreview.querySelectorAll('[data-gonako-handle]').forEach(el => {
      if (el.matches('input, textarea, select')) {
        const field = { value: el.value };
        if (el.matches('input[type="checkbox"], input[type="radio"]')) field.checked = el.checked;
        values[el.dataset.gonakoHandle] = field;
      }
    });
    return values;
  }

  function appendGUIOutput(text) {
    if (!text) return;
    if (output.textContent === '（出力なし）') output.textContent = '';
    output.textContent += text;
    output.className = 'output has-content';
  }

  function reportGUIEventError(message) {
    appendGUIOutput(`\n${message}\n`);
    execStatus.textContent = 'イベントエラー';
    execStatus.className = 'status-indicator error';
    setStatus(`イベントエラー: ${message}`);
  }

  // イベント処理はGo側で非同期に走る。同期実行だとハンドラ内の『言う』が
  // ダイアログの応答を待ち、その応答を返すこの関数はイベントの終了を
  // 待っている、という行き詰まりでウィンドウが固まっていた（#59）。
  // extra は payload へ足す専用フィールド（dropFiles: ドロップされたファイルの配列、key: 押されたキー名）。
  // mousemove は高頻度なので集約する。送信中の同じハンドルの mousemove は
  // 最新の引数だけ覚えて戻り、送信が終わったら最新分を1回だけ送る（中間の移動は捨てる）。
  const guiMoveBusy = new Set();
  const guiMovePending = new Map();
  async function sendGUIEvent(handle, eventName, extra) {
    if (eventName !== 'mousemove') return sendGUIEventNow(handle, eventName, extra);
    if (guiMoveBusy.has(handle)) {
      guiMovePending.set(handle, [handle, eventName, extra]);
      return;
    }
    guiMoveBusy.add(handle);
    try {
      await sendGUIEventNow(handle, eventName, extra);
    } finally {
      guiMoveBusy.delete(handle);
      const next = guiMovePending.get(handle);
      guiMovePending.delete(handle);
      if (next) sendGUIEvent(...next);
    }
  }

  async function sendGUIEventNow(handle, eventName, extra) {
    if (!activeGUIRunID || typeof window.startNakoEvent !== 'function') return;
    try {
      const started = parseBoundJSON(await window.startNakoEvent(
        activeGUIRunID, Number(handle), eventName, { values: collectGUIValues(), ...(extra || {}) }
      ));
      if (started.error) {
        reportGUIEventError(started.error);
        return;
      }
      const eventRunID = started.runId;
      for (;;) {
        const status = parseBoundJSON(await window.pollNakoRun(eventRunID));
        // イベントは画面からしか来ない＝ウィンドウモード。『表示』は画面
        // プレビュー側に描かれるので、出力欄には出さない（二重表示になる）。
        // ポーリングで取り出した画面操作は、読まないと二度と出てこない。
        if (status.operations && status.operations.length > 0) {
          applyGUIOperations(status.operations);
        }
        if (status.dialog) {
          const answer = await showNakoDialog(status.dialog);
          await window.resolveNakoDialog(eventRunID, status.dialog.id, answer.text, answer.accepted);
          continue;
        }
        if (status.done) {
          const result = status.result || {};
          if (result.error) reportGUIEventError(result.error);
          return;
        }
        await new Promise(resolve => setTimeout(resolve, 20));
      }
    } catch (err) {
      appendGUIOutput(`\n[イベントエラー] ${err.message || err}\n`);
    }
  }

  function applyGUIOperations(operations) {
    const findElement = handle => {
      const key = Number(handle);
      const cached = guiElements.get(key);
      if (cached) return cached;
      const found = windowPreview.querySelector(`[data-gonako-handle="${handle}"]`);
      if (found) guiElements.set(key, found);
      return found;
    };
    // text/html で中身を置き換える前に、旧子孫のキャッシュを捨てる(el自身は残す)。
    // DOM内の子孫はdata-gonako-handleで、生成直後で未接続の子孫はcontainsで拾う。
    const dropCachedDescendants = el => {
      const stale = new Set();
      el.querySelectorAll('[data-gonako-handle]').forEach(child => stale.add(child));
      for (const [handle, candidate] of guiElements) {
        if (candidate !== el && (stale.has(candidate) || el.contains(candidate))) guiElements.delete(handle);
      }
    };
    operations.forEach(op => {
      // ウィンドウのハンドル0はGo側のJSONでは省略される。
      if (op.type === 'listen' && Number(op.handle || 0) === 0 && op.event === 'drop') {
        if (windowPreview.dataset.gonakoWindowDrop) return;
        windowPreview.dataset.gonakoWindowDrop = '1';
        // フルパスはネイティブ側で取得する(未対応環境ではファイル名のまま)。
        if (typeof window.enableFileDropPaths === 'function') window.enableFileDropPaths().catch(() => {});
        document.addEventListener('dragover', event => event.preventDefault(), true);
        document.addEventListener('drop', event => {
          event.preventDefault();
          const files = Array.from(event.dataTransfer?.files || []);
          const bridge = window.chrome?.webview;
          if (bridge && typeof bridge.postMessageWithAdditionalObjects === 'function') {
            const requestId = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
            const onMessage = messageEvent => {
              const result = messageEvent.data;
              if (result?.type !== 'gonako-file-drop-paths' || result.requestId !== requestId) return;
              bridge.removeEventListener('message', onMessage);
              sendGUIEvent(0, 'drop', { dropFiles: result.paths || [] });
            };
            bridge.addEventListener('message', onMessage);
            try {
              bridge.postMessageWithAdditionalObjects(`gonako-file-drop-paths:${requestId}`, files);
              return;
            } catch (_) {
              bridge.removeEventListener('message', onMessage);
            }
          }
          const names = files.map(file => file.path || file.name).filter(Boolean);
          sendGUIEvent(0, 'drop', { dropFiles: names });
        }, true);
        return;
      }
      if (op.type === 'create') {
        let el;
        if (op.tag === 'submit') {
          el = document.createElement('button');
          el.type = 'submit';
        } else {
          el = document.createElement(op.tag || 'div');
          if (op.tag === 'input') el.type = 'text';
        }
        el.dataset.gonakoHandle = String(op.handle);
        guiElements.set(Number(op.handle), el);
        el.classList.add('gonako-part');
        if (op.name) el.name = op.name;
        Object.entries(op.attributes || {}).forEach(([key, value]) => el.setAttribute(key, value));
        Object.entries(op.styles || {}).forEach(([key, value]) => { el.style[key] = value; });
        if (op.html) {
          el.innerHTML = op.html;
        } else if (el.matches('input, textarea, select')) {
          el.value = op.text || '';
        } else {
          el.textContent = op.text || '';
        }
        if (op.checked) el.checked = true;
        if (!op.detached) {
          const parent = op.parent ? findElement(op.parent) : windowPreview;
          if (parent) parent.appendChild(el);
        }
        return;
      }

      const el = findElement(op.handle);
      if (!el) return;
      if (op.type === 'clear') {
        el.replaceChildren();
      } else if (op.type === 'append') {
        const parent = op.parent ? findElement(op.parent) : windowPreview;
        if (parent) parent.appendChild(el);
      } else if (op.type === 'remove') {
        for (const [handle, candidate] of guiElements) {
          if (candidate === el || el.contains(candidate)) guiElements.delete(handle);
        }
        el.remove();
      } else if (op.type === 'text') {
        if (el.matches('input, textarea, select')) {
          el.value = op.text || '';
        } else {
          dropCachedDescendants(el);
          el.textContent = op.text || '';
        }
      } else if (op.type === 'html') {
        dropCachedDescendants(el);
        el.innerHTML = op.html || '';
      } else if (op.type === 'styles') {
        Object.entries(op.styles || {}).forEach(([key, value]) => { el.style[key] = value; });
      } else if (op.type === 'attributes') {
        Object.entries(op.attributes || {}).forEach(([key, value]) => el.setAttribute(key, value));
        // 操作済みのcheckboxはchecked属性を足しても状態が変わらないので、直接選択する。
        if (Object.prototype.hasOwnProperty.call(op.attributes || {}, 'checked')) el.checked = true;
      } else if (op.type === 'checked') {
        el.checked = !!op.checked;
      } else if (op.type === 'listen') {
        const marker = `gonakoEvent${op.event}`;
        if (el.dataset[marker]) return;
        el.dataset[marker] = '1';
        if (op.event === 'keydown') {
          // キー入力を受けられるよう、要素をフォーカス可能にして、
          // クリックされたらフォーカスを移す (キャンバスでゲームを操作するため)。
          if (!el.hasAttribute('tabindex')) el.tabIndex = 0;
          el.addEventListener('pointerdown', () => el.focus());
        }
        el.addEventListener(op.event, event => {
          if (op.event === 'submit') event.preventDefault();
          if (op.event === 'keydown') {
            // キャンバス上の矢印キーやスペースで画面がスクロールしないようにする。
            // 入力欄やテキストエリアでは、文字入力とカーソル移動を妨げない。
            const tag = (event.target && event.target.tagName || '').toLowerCase();
            const typing = tag === 'input' || tag === 'textarea' || (event.target && event.target.isContentEditable);
            if (!typing && ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', ' '].includes(event.key)) event.preventDefault();
            sendGUIEvent(op.handle, op.event, { key: event.key });
            return;
          }
          if (['click', 'mousedown', 'mouseup', 'mousemove', 'mouseenter', 'mouseleave', 'wheel', 'dblclick', 'contextmenu'].includes(op.event)) {
            // 右クリックはブラウザのメニューを出さず、ゲームなどで使えるようにする。
            if (op.event === 'contextmenu') event.preventDefault();
            // 座標は「ハンドラを登録した要素」の左上が原点（offsetX は子要素基準になるので使わない）。
            const r = el.getBoundingClientRect();
            // 押したボタンはボタン操作のあるイベントだけ送る（mousemove等の button は常に0で紛らわしい）。
            const hasButton = ['mousedown', 'mouseup', 'click', 'dblclick', 'contextmenu'].includes(op.event);
            sendGUIEvent(op.handle, op.event, { mouseX: event.clientX - r.left, mouseY: event.clientY - r.top, ...(hasButton ? { mouseButton: event.button } : {}), wheelDelta: event.deltaY || 0 });
            return;
          }
          sendGUIEvent(op.handle, op.event);
        });
      } else if (op.type === 'canvas') {
        const drawing = op.canvas;
        const ctx = el.getContext('2d');
        if (!ctx || !drawing) return;
        const c = drawing.coordinates || [];
        ctx.save();
        // 各命令の色・線幅を独立させ、不正なCSS色は黒として描く。
        ctx.strokeStyle = ctx.fillStyle = '#000000';
        ctx.strokeStyle = drawing.strokeColor || '#000000';
        ctx.fillStyle = drawing.fillColor || '#000000';
        ctx.lineWidth = drawing.lineWidth || 1;
        if (drawing.transform) ctx.setTransform(...drawing.transform);
        if (drawing.action === 'clear') {
          ctx.clearRect(0, 0, el.width, el.height);
        } else if (drawing.action === 'line') {
          ctx.beginPath();
          ctx.moveTo(c[0], c[1]);
          ctx.lineTo(c[2], c[3]);
          ctx.stroke();
        } else if (drawing.action === 'rect') {
          ctx.fillRect(c[0], c[1], c[2], c[3]);
          ctx.strokeRect(c[0], c[1], c[2], c[3]);
        } else if (drawing.action === 'circle') {
          ctx.beginPath();
          ctx.arc(c[0], c[1], c[2], 0, Math.PI * 2);
          ctx.fill();
          ctx.stroke();
        } else if (drawing.action === 'ellipse') {
          ctx.beginPath();
          ctx.ellipse(...c, !!drawing.counterclockwise);
          ctx.fill();
          ctx.stroke();
        } else if (drawing.action === 'polygon') {
          ctx.beginPath();
          ctx.moveTo(c[0], c[1]);
          for (let i = 2; i < c.length; i += 2) ctx.lineTo(c[i], c[i + 1]);
          ctx.closePath();
          ctx.fill();
          ctx.stroke();
        } else if (drawing.action === 'text') {
          ctx.font = '10px sans-serif';
          if (drawing.font) ctx.font = drawing.font;
          ctx.fillText(drawing.text || '', c[0], c[1]);
        }
        ctx.restore();
      } else if (op.type === 'focus') {
        el.focus();
      }
    });
  }

  // 実行結果のDOMを保持したまま、ヘルプの表示だけを切り替える。
  function selectOutputTab(tab) {
    const isHelp = tab === 'help';
    resultPanel.hidden = isHelp;
    helpPanel.hidden = !isHelp;
    paneOutput.classList.toggle('showing-help', isHelp);
    resultTab.classList.toggle('active', !isHelp);
    helpTab.classList.toggle('active', isHelp);
    resultTab.setAttribute('aria-selected', String(!isHelp));
    helpTab.setAttribute('aria-selected', String(isHelp));
    resultTab.tabIndex = isHelp ? -1 : 0;
    helpTab.tabIndex = isHelp ? 0 : -1;
  }
  resultTab.addEventListener('click', () => selectOutputTab('result'));
  helpTab.addEventListener('click', () => selectOutputTab('help'));
  [resultTab, helpTab].forEach((tab, index) => {
    tab.addEventListener('keydown', (event) => {
      if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
      event.preventDefault();
      const next = event.key === 'Home' ? 0 : event.key === 'End' ? 1 : 1 - index;
      selectOutputTab(next === 0 ? 'result' : 'help');
      [resultTab, helpTab][next].focus();
    });
  });

  // 本体終了後もタイマーを発火させるポンプ (#528)。GUIプレビューが
  // 生きている間、一定間隔で Go 側のタイマーを現在時刻まで進め、
  // 生まれた画面操作を反映する。プレビューが差し替われば自動で止まる。
  let guiPumpTimer = null;
  let guiPumpBusy = false;

  function stopGUIPump() {
    if (guiPumpTimer !== null) {
      clearInterval(guiPumpTimer);
      guiPumpTimer = null;
    }
  }

  function startGUIPump() {
    stopGUIPump();
    if (typeof window.pumpNakoTimers !== 'function') return;
    guiPumpTimer = setInterval(async () => {
      if (!activeGUIRunID) { stopGUIPump(); return; }
      if (guiPumpBusy) return;
      guiPumpBusy = true;
      try {
        const started = parseBoundJSON(await window.pumpNakoTimers(activeGUIRunID));
        if (!started || started.error || !started.runId) return;
        const pumpRunID = started.runId;
        for (;;) {
          const status = parseBoundJSON(await window.pollNakoRun(pumpRunID));
          if (status.operations && status.operations.length > 0) {
            applyGUIOperations(status.operations);
          }
          if (status.dialog) {
            const answer = await showNakoDialog(status.dialog);
            await window.resolveNakoDialog(pumpRunID, status.dialog.id, answer.text, answer.accepted);
            continue;
          }
          if (status.done) {
            const result = status.result || {};
            if (result.error) reportGUIEventError(result.error);
            break;
          }
          await new Promise(resolve => setTimeout(resolve, 10));
        }
      } catch (_) {
        // バインディングが一時的に失敗しても、次の間隔で再試行する。
      } finally {
        guiPumpBusy = false;
      }
    }, 50);
  }

  function setOutputPanelOpen(open) {
    if (open === outputPanelOpen) return;
    outputPanelOpen = open;
    btnToggleOutput.setAttribute('aria-expanded', String(open));
    btnToggleOutput.classList.toggle('active', open);
    paneOutput.classList.toggle('is-closed', !open);
    splitterH.classList.toggle('is-closed', !open);

    if (open) {
      if (editorLayoutBeforeOutputClose) {
        paneEditor.style.flex = editorLayoutBeforeOutputClose.flex;
        paneEditor.style.height = editorLayoutBeforeOutputClose.height;
      }
      editorLayoutBeforeOutputClose = null;
    } else {
      editorLayoutBeforeOutputClose = {
        flex: paneEditor.style.flex,
        height: paneEditor.style.height
      };
      paneEditor.style.flex = '1';
      paneEditor.style.height = 'auto';
    }
  }

  btnCloseOutput.addEventListener('click', () => setOutputPanelOpen(false));
  btnToggleOutput.addEventListener('click', () => setOutputPanelOpen(!outputPanelOpen));

  async function runCode() {
    setOutputPanelOpen(true);
    selectOutputTab('result');
    if (runInFlight) return; // 実行中の再実行は、実行ボタンと同じく受け付けない
    const code = editor.value;
    if (!code.trim()) {
      output.textContent = '（プログラムが空です）';
      output.className = 'output';
      return;
    }
    runInFlight = true;

    const runMode = selectAppType.value;
    const isWindowMode = runMode === 'window';
    const isNewWindowMode = runMode === 'newwindow';
    const isWNako3Mode = runMode === 'wnako3';
    execStatus.textContent = '実行中...';
    execStatus.className = 'status-indicator running';
    btnRun.disabled = true;
    setStatus(`実行中 (${runModeLabels[runMode] || runMode})...`);

    // 前回の実行結果を消し、途中経過をこの実行の分だけ積み上げていく。
    output.textContent = '';
    output.className = 'output';
    windowPreview.innerHTML = '';
    guiElements.clear();
    windowPreview.style.display = 'none';
    hideDocPreview();
    stopGUIPump();
    activeGUIRunID = 0;
    btnStop.disabled = true;
    currentRunID = 0;

    // 「ウィンドウ(GUI)」は別プロセス・別ウィンドウで動くので、エディタ側は
    // 起動を依頼するだけでポーリングも画面プレビューも行わない(#97)。
    // 「ブラウザ(wnako3)」も同じく別プロセス・別ウィンドウで動く(#63)。
    if (isNewWindowMode || isWNako3Mode) {
      try {
        const raw = isWNako3Mode
          ? await window.runNakoInWNako3(code, currentFilePath || '')
          : await window.runNakoInNewWindow(code, currentFilePath || '');
        const data = typeof raw === 'string' ? JSON.parse(raw) : raw;
        if (data.error) {
          output.textContent = data.error;
          output.className = 'output has-error';
          execStatus.textContent = 'エラー';
          execStatus.className = 'status-indicator error';
          setStatus('新しいウィンドウを起動できませんでした');
        } else {
          execStatus.textContent = '起動しました';
          execStatus.className = 'status-indicator success';
          setStatus('新しいウィンドウで実行を開始しました');
        }
      } catch (err) {
        output.textContent = `[システムエラー] ${err.message || err}`;
        output.className = 'output has-error';
        execStatus.textContent = 'エラー';
        execStatus.className = 'status-indicator error';
        setStatus(`システムエラー: ${err}`);
      } finally {
        runInFlight = false;
        btnRun.disabled = false;
      }
      return;
    }

    const startTime = performance.now();
    const usesAsyncRun = typeof window.startNakoFile === 'function' && typeof window.pollNakoRun === 'function';
    // 非同期実行のときだけ停止できる (#590)。同期フォールバックは実行中
    // UIスレッドを塞ぐので、押せるのに効かないボタンにしない。
    if (usesAsyncRun) btnStop.disabled = false;

    try {
      let result;
      if (usesAsyncRun) {
        const runId = await window.startNakoFile(code, currentFilePath || '', isWindowMode);
        currentRunID = runId;
        result = await waitForNakoRun(runId, isWindowMode);
      } else if (typeof window.runNakoFile === 'function') {
        result = await window.runNakoFile(code, currentFilePath || '', isWindowMode);
      } else {
        result = JSON.stringify({
          ok: true,
          output: "※ WebViewバインディング準備中...\n" + code,
          error: ""
        });
      }

      const elapsed = ((performance.now() - startTime) / 1000).toFixed(3);
      let data = {};
      try {
        data = typeof result === 'string' ? JSON.parse(result) : result;
      } catch {
        data = { ok: true, output: String(result), error: "" };
      }

      // 非同期実行では出力も画面操作も waitForNakoRun のポーリングで
      // 反映済みで、data には残っていない。同期フォールバック
      // (runNakoFile) のときだけ data から取り出す。
      // ウィンドウモードでは『表示』は画面プレビューに描かれるので、
      // 出力欄にはエラーだけを出す。
      if (data.stopped) {
        // 停止ボタンで止めたのはエラーではない (#590)
        stopGUIPump();
        activeGUIRunID = 0;
        execStatus.textContent = '停止しました';
        execStatus.className = 'status-indicator';
        setStatus('実行を停止しました');
        if (!usesAsyncRun && !isWindowMode) output.textContent = data.output || '';
      } else if (data.error) {
        if (!usesAsyncRun && !isWindowMode) output.textContent = data.output || '';
        output.textContent += (output.textContent ? '\n' : '') + data.error;
        output.className = 'output has-error';
        execStatus.textContent = `エラー (${elapsed}s)`;
        execStatus.className = 'status-indicator error';
        setStatus(`実行エラー (${elapsed}秒)`);
        windowPreview.style.display = 'none';
      } else {
        if (!isWindowMode && !usesAsyncRun) output.textContent = data.output || '';
        execStatus.textContent = `完了 (${elapsed}s)`;
        execStatus.className = 'status-indicator success';
        setStatus(`実行完了 (${elapsed}秒)`);

        if (isWindowMode && data.operations && data.operations.length > 0) {
          windowPreview.style.display = 'block';
          activeGUIRunID = data.runId || activeGUIRunID || 0;
          applyGUIOperations(data.operations);
        }
        // ストリーミングで画面部品が出ていれば既に 'block' になっている。
        // 最後まで何も描かれなければGUIではないので隠したままにする。
        if (windowPreview.style.display !== 'block') {
          activeGUIRunID = 0;
          windowPreview.style.display = 'none';
        }
        // 画面にも出力欄にも何も出なかったときだけ、空でないことを示す。
        if (!output.textContent && windowPreview.style.display !== 'block') {
          output.textContent = '（出力なし）';
        }
        if (output.textContent) output.className = 'output has-content';
      }
    } catch (err) {
      output.textContent = `[システムエラー] ${err.message || err}`;
      output.className = 'output has-error';
      execStatus.textContent = 'エラー';
      execStatus.className = 'status-indicator error';
      setStatus(`システムエラー: ${err}`);
      windowPreview.style.display = 'none';
    } finally {
      runInFlight = false;
      btnRun.disabled = false;
      currentRunID = 0;
      // 実行後もタイマーのポンプが続くときは、停止ボタンをポンプ停止用に残す
      if (!activeGUIRunID) btnStop.disabled = true;
    }
  }

  btnStop.addEventListener('click', async () => {
    const target = currentRunID || activeGUIRunID;
    if (!target || typeof window.stopNakoRun !== 'function') return;
    btnStop.disabled = true;
    let accepted = false;
    try {
      accepted = await window.stopNakoRun(target);
    } catch {
      accepted = false;
    }
    if (!accepted) {
      // 停止が届かなかった (対象の実行がもう無いなど)。押せる状態に戻す。
      if (runInFlight || activeGUIRunID) btnStop.disabled = false;
      return;
    }
    if (!runInFlight) {
      // 本体が終わった後のタイマー実行を止めた場合。ポンプも止める。
      stopGUIPump();
      activeGUIRunID = 0;
      execStatus.textContent = '停止しました';
      execStatus.className = 'status-indicator';
      setStatus('実行を停止しました');
    }
    // 本体実行中の場合は、ポーリング側が stopped を受け取って表示する。
  });

  // 整形前のオフセットoldOffsetを、整形後のnewText側のオフセットへ変換する。
  // 整形（format.Program）は行頭のインデントのほか、行内の空白・記号を書き換え、
  // コロン記法への変換では『ここまで』の行を消すこともある。そこで、まず前後の
  // 一致部分（変更の無い先頭・末尾）にあるカーソルはそのままずらし、変更のある
  // 範囲では、消えた行を飛ばして行を対応付け、行の中の空白以外の文字数を
  // 数えて同じ文字の位置へ移す（記号の書き換えは1文字を1文字に置き換える）。
  // オフセットの単純な使い回しではカーソルがずれる（Devin指摘）。
  function mapOffsetAfterFormat(oldText, newText, oldOffset) {
    // 先頭の一致部分
    let prefix = 0;
    const minLen = Math.min(oldText.length, newText.length);
    while (prefix < minLen && oldText[prefix] === newText[prefix]) prefix++;
    if (oldOffset <= prefix) return oldOffset;
    // 末尾の一致部分（先頭の一致部分とは重ねない）
    let suffix = 0;
    while (suffix < minLen - prefix &&
      oldText[oldText.length - 1 - suffix] === newText[newText.length - 1 - suffix]) suffix++;
    if (oldOffset >= oldText.length - suffix) {
      return newText.length - (oldText.length - oldOffset);
    }

    const oldLines = oldText.split('\n');
    const newLines = newText.split('\n');
    let row = 0;
    let remaining = oldOffset;
    for (; row < oldLines.length; row++) {
      const lineLen = oldLines[row].length;
      if (remaining <= lineLen || row === oldLines.length - 1) break;
      remaining -= lineLen + 1; // 改行の分
    }
    const oldLine = oldLines[row] || '';
    const col = Math.max(0, Math.min(remaining, oldLine.length));

    // コロン記法への変換では『ここまで』だけの行が消えるので、行番号が
    // ずれる。先頭から順に、消えた行を飛ばしながら行を対応付ける。
    const isBlockEnd = (line) => /^[ \t\u3000]*(ここまで|💧)[。.]?[ \t\u3000]*$/.test(line);
    let newRow = 0;
    for (let i = 0; i < row; i++) {
      const deleted = isBlockEnd(oldLines[i]) &&
        !(newRow < newLines.length && isBlockEnd(newLines[newRow]));
      if (!deleted) newRow++;
    }
    newRow = Math.max(0, Math.min(newRow, newLines.length - 1));
    const newLine = newLines[newRow] || '';

    // 空白以外の文字をいくつ過ぎたかで、同じ文字の位置を探す。
    const isSpace = (ch) => ch === ' ' || ch === '\t' || ch === '\u3000';
    let count = 0;
    for (let i = 0; i < col; i++) {
      if (!isSpace(oldLine[i])) count++;
    }
    let newCol = 0;
    if (count === 0) {
      // インデント部分にいた場合は、新しいインデントの範囲に収める。
      const newIndentLen = newLine.length - newLine.replace(/^[ \t\u3000]+/, '').length;
      newCol = Math.min(col, newIndentLen);
    } else {
      let seen = 0;
      while (newCol < newLine.length && seen < count) {
        if (!isSpace(newLine[newCol])) seen++;
        newCol++;
      }
    }
    newCol = Math.max(0, Math.min(newCol, newLine.length));

    let offset = 0;
    for (let i = 0; i < newRow; i++) offset += newLines[i].length + 1;
    return offset + newCol;
  }


  // 文法チェック・自動整形の非同期応答を待つ間に、利用者が編集を続けたり
  // 別のファイルへ切り替えたりできる。応答が届いた時点で送信時の内容から
  // 変わっていれば、古い結果でエディタや表示を上書きしないよう捨てる
  // （Devin指摘: 解析中の編集を古い結果が上書きする）。
  function isStaleRequest(requestCode, requestFilePath) {
    return editor.value !== requestCode || currentFilePath !== requestFilePath;
  }

  // 応答が古くなっていて結果を捨てるとき、状態表示が開始時の「実行中」
  // メッセージのままなら中止を伝える。既に他の操作（保存・実行など）が
  // 状態表示を書き換えていれば、それを消さないよう何もしない
  // （Devin指摘: 中止表示が他操作の状態を上書きする／逆に実行中表示が残り続ける）。
  function reportStaleIfIdle(inProgressMsg, staleMsg) {
    if (statusMsg.textContent === inProgressMsg) {
      setStatus(staleMsg);
    }
  }

  // 文法チェックや整形の命令セットは実行モードで決める（#301）。
  function isWNakoRunMode() {
    return selectAppType.value === 'wnako3';
  }

  const syntaxCheckStatus = '文法チェック中...';
  const docTestRunStatus = '文法チェック完了。DocTestを実行しています...';

  // 画面が結果を受け取る前に編集されたDocTestは表示しない。
  // 実行自体は裏で続くので、完了を読み捨てて結果の置き場を空ける。
  function discardEditorDocTest(runId) {
    if (!runId || typeof window.pollEditorDocTest !== 'function') return;
    void (async () => {
      for (;;) {
        const status = parseBoundJSON(await window.pollEditorDocTest(runId));
        if (status.done) return;
        await new Promise(resolve => setTimeout(resolve, 50));
      }
    })();
  }

  function showSyntaxError(text, status) {
    output.textContent = text || '文法エラーがあります';
    output.className = 'output has-error';
    execStatus.textContent = 'エラー';
    execStatus.className = 'status-indicator error';
    setStatus(status || '文法チェックでエラーが見つかりました');
  }

  function showSyntaxSuccess(text, status) {
    output.textContent = text || '文法エラーはありません';
    output.className = 'output has-content';
    execStatus.textContent = 'OK';
    execStatus.className = 'status-indicator success';
    setStatus(status || '文法チェック完了: エラーはありません');
  }

  // DocTestの完了を待つ。編集されていたら null を返し、結果は捨てる。
  async function waitForEditorDocTest(runId, requestCode, requestFilePath) {
    for (;;) {
      if (isStaleRequest(requestCode, requestFilePath)) {
        discardEditorDocTest(runId);
        reportStaleIfIdle(docTestRunStatus, 'DocTest: 待機中に編集されたため中止しました');
        return null;
      }
      const status = parseBoundJSON(await window.pollEditorDocTest(runId));
      if (status.done) return status;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
  }

  // 文法チェック（#118）。プログラム本体は実行しない。
  // DocTestが含まれ、文法エラーが無いときだけサンプルを実行する（#516）。
  // 実行はポーリングで受け取り、ダイアログ待ちでエディタを止めない。
  async function checkSyntax() {
    const code = editor.value;
    const filePath = currentFilePath;
    if (!code.trim()) {
      setStatus('（プログラムが空です）');
      return;
    }
    setOutputPanelOpen(true);
    selectOutputTab('result');
    hideDocPreview();
    btnSyntaxCheck.disabled = true;
    setStatus(syntaxCheckStatus);
    try {
      // 実行モードの命令セットで調べる。ブラウザ(wnako3)モードではwnako専用の
      // 命令が使えるので、gonakoの命令一覧で調べると誤ってエラーになる（#301）。
      const checker = isWNakoRunMode() ? window.checkWNakoSyntax : window.checkNakoSyntax;
      const raw = await checker(code, filePath || '');
      const data = typeof raw === 'string' ? JSON.parse(raw) : raw;
      if (isStaleRequest(code, filePath)) {
        if (data && data.doctest && data.doctest.runId) {
          discardEditorDocTest(data.doctest.runId);
        }
        reportStaleIfIdle(syntaxCheckStatus, '文法チェック: 待機中に編集されたため中止しました');
        return;
      }
      if (!data.ok) {
        showSyntaxError(data.error || data.text);
        return;
      }
      if (data.doctest && data.doctest.pending) {
        if (typeof window.pollEditorDocTest !== 'function') {
          showSyntaxSuccess(data.text, '文法チェック完了: エラーはありません');
          return;
        }
        const total = data.doctest.total ? ` ${data.doctest.total}件` : '';
        output.textContent = `文法エラーはありません\n\nDocTest${total}を実行しています...`;
        output.className = 'output has-content';
        execStatus.textContent = '確認中';
        execStatus.className = 'status-indicator running';
        setStatus(docTestRunStatus);
        const status = await waitForEditorDocTest(data.doctest.runId, code, filePath);
        if (!status) return;
        if (isStaleRequest(code, filePath)) {
          reportStaleIfIdle(docTestRunStatus, 'DocTest: 待機中に編集されたため中止しました');
          return;
        }
        if (!status.ok) {
          showSyntaxError(status.text || status.error, 'DocTestで失敗があります');
          return;
        }
        const doneStatus = (status.text && status.text.indexOf('DocTest') >= 0)
          ? '文法チェック完了。DocTestを確認しました'
          : '文法チェック完了: エラーはありません';
        showSyntaxSuccess(status.text, doneStatus);
        return;
      }
      const doneStatus = (data.text && data.text.indexOf('DocTest') >= 0)
        ? '文法チェック完了。DocTestを確認しました'
        : undefined;
      showSyntaxSuccess(data.text, doneStatus);
    } catch (err) {
      if (isStaleRequest(code, filePath)) {
        reportStaleIfIdle(syntaxCheckStatus, '文法チェック: 待機中に編集されたため中止しました');
        return;
      }
      output.textContent = `[システムエラー] ${err.message || err}`;
      output.className = 'output has-error';
      setStatus(`システムエラー: ${err}`);
    } finally {
      btnSyntaxCheck.disabled = false;
    }
  }

  // 自動整形（#118・#120）。ファイルへは書き戻さず、エディタのバッファだけを
  // 整形結果に置き換える。保存は利用者が別途行う。
  // colonがtrueなら、ブロックをコロン記法に書き換える。
  async function formatCode(colon) {
    const code = editor.value;
    const filePath = currentFilePath;
    if (!code.trim()) {
      setStatus('（プログラムが空です）');
      return;
    }
    menuItemFormat.disabled = true;
    menuItemFormatColon.disabled = true;
    setStatus('自動整形中...');
    try {
      // 整形も構文解析するので、文法チェックと同じく実行モードの命令セットを使う（#301）。
      const formatter = isWNakoRunMode()
        ? (colon ? window.formatWNakoCodeColon : window.formatWNakoCode)
        : (colon ? window.formatNakoCodeColon : window.formatNakoCode);
      const raw = await formatter(code, filePath || '');
      if (isStaleRequest(code, filePath)) {
        reportStaleIfIdle('自動整形中...', '自動整形: 待機中に編集されたため中止しました');
        return;
      }
      const data = typeof raw === 'string' ? JSON.parse(raw) : raw;
      if (!data.ok) {
        setOutputPanelOpen(true);
        selectOutputTab('result');
        output.textContent = data.error || '整形できませんでした';
        output.className = 'output has-error';
        setStatus('自動整形に失敗しました');
        return;
      }
      if (!data.changed) {
        setStatus('自動整形: 変更はありません');
        return;
      }
      const selStart = mapOffsetAfterFormat(code, data.formatted, editor.selectionStart);
      const selEnd = mapOffsetAfterFormat(code, data.formatted, editor.selectionEnd);
      const direction = editor.selectionDirection;
      editor.value = data.formatted;
      editor.setSelectionRange(
        Math.min(selStart, selEnd),
        Math.max(selStart, selEnd),
        direction
      );
      updateFileTitleDisplay();
      updateLineNumbers();
      updateCharCount();
      updateCursorPos();
      setStatus('自動整形が完了しました');
    } catch (err) {
      if (isStaleRequest(code, filePath)) {
        reportStaleIfIdle('自動整形中...', '自動整形: 待機中に編集されたため中止しました');
        return;
      }
      setStatus(`システムエラー: ${err.message || err}`);
    } finally {
      menuItemFormat.disabled = false;
      menuItemFormatColon.disabled = false;
    }
  }

  function setStatus(msg) {
    statusMsg.textContent = msg;
  }

  // --- スプリッター処理 ---
  let isDraggingV = false;

  splitterV.addEventListener('mousedown', () => {
    isDraggingV = true;
    splitterV.classList.add('dragging');
    document.body.style.cursor = 'col-resize';
  });

  let isDraggingH = false;

  splitterH.addEventListener('mousedown', () => {
    isDraggingH = true;
    splitterH.classList.add('dragging');
    document.body.style.cursor = 'row-resize';
  });

  window.addEventListener('mousemove', (e) => {
    if (isDraggingV) {
      const containerRect = document.querySelector('.workspace').getBoundingClientRect();
      const newWidth = e.clientX - containerRect.left;
      if (newWidth >= 160 && newWidth <= 600) {
        sidebar.style.width = `${newWidth}px`;
      }
    }
    if (isDraggingH) {
      const paneRect = mainPane.getBoundingClientRect();
      const newHeight = e.clientY - paneRect.top;
      if (newHeight >= 100 && newHeight <= paneRect.height - 80) {
        paneEditor.style.flex = 'none';
        paneEditor.style.height = `${newHeight}px`;
      }
    }
  });

  window.addEventListener('mouseup', () => {
    if (isDraggingV) {
      isDraggingV = false;
      splitterV.classList.remove('dragging');
      document.body.style.cursor = '';
    }
    if (isDraggingH) {
      isDraggingH = false;
      splitterH.classList.remove('dragging');
      document.body.style.cursor = '';
    }
  });

  // --- ユーティリティ ---
  function escapeHtml(str) {
    if (!str) return '';
    return str.replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#039;');
  }

  function formatBytes(bytes) {
    if (bytes === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
  }

  // 起動直後は編集に集中できるよう結果欄を閉じる。実行・命令ヘルプで再表示する。
  setOutputPanelOpen(false);

  // --- 初期化呼び出し ---
  loadTemplates();
  loadCommands();

  if (typeof window.getAppInfo === 'function') {
    window.getAppInfo().then(infoStr => {
      try {
        const info = JSON.parse(infoStr);
        currentOS = info.os || '';
        currentAppVersion = info.version || '';
        versionInfo.textContent = `gonako-gui v${currentAppVersion} (${info.os}/${info.arch})`;
        homeDirPath = info.homeDir || '';
        desktopDirPath = info.desktopDir || homeDirPath;
        defaultDirPath = info.defaultDir || '';
        if (!currentDirPath) {
          currentDirPath = defaultDirPath || desktopDirPath;
          currentDirDisplay.textContent = currentDirPath;
          currentDirDisplay.title = currentDirPath;
        }
        if (labelRevealFinder) {
          if (info.os === 'darwin') {
            labelRevealFinder.textContent = 'Finderで表示';
          } else if (info.os === 'windows') {
            labelRevealFinder.textContent = 'エクスプローラーで表示';
          } else {
            labelRevealFinder.textContent = 'ファイルマネージャーで表示';
          }
        }
        if (info.initialFile) {
          openFile(info.initialFile, pathBaseName(info.initialFile));
        }
      } catch {
        versionInfo.textContent = `gonako-gui`;
      }
    });
  }
});
