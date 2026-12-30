// 梱包プログラムの実行画面。bundled.go が app.css とともに app.html へ
// 埋め込み、WebView に渡す（WebView の SetHtml は単一のHTML文字列しか
// 受け取れないため、外部ファイル参照ではなく埋め込みにしている）。
//
// Go側とのやり取りは main.go が Bind した4つの関数だけ。
//   pollNakoRun(runId)                          途中経過を取り出す
//   startNakoEvent(runId, handle, name, payload) イベントハンドラを起動する
//   resolveNakoDialog(runId, id, text, ok)      ダイアログの応答を返す
//   closeBundledWindow()                        利用者がウィンドウを閉じる操作に使う

const root = document.getElementById('gonako-screen');
const runId = Number(document.body.dataset.runId);
let state = { runId };
// documentへ未接続の要素も、追加されるまでハンドルで保持する。
const elements = new Map();

// ページのリロード・移動で、Go側が応答を待っているダイアログを打ち切る。
// 打ち切らないと、ダイアログ待ちの実行が execMu を握ったまま残り、
// 次の実行がデッドロックする（⑫）。cancelGonakoDialogs はwnako3の命令
// ブリッジ（commandBridge）の待機を打ち切るもので、無い場合もある。
//
// beforeunload と pagehide は同じ離脱で続けて発火する。Go側の
// cancelPendingDialogs は2回目もパニックしない（待機が無ければ 0）が、
// 呼ぶたびに dialogEpoch を進める。離脱1回につき1回だけ呼ぶ。
//
// アプリ内に留まる確認（beforeunload で preventDefault や returnValue を
// 返すハンドラ）を将来足した場合、利用者が留まるを選んでも本関数は既に
// 走っており、待機中ダイアログが誤って打ち切られる。現状そのような
// ハンドラは無い。足すときは打ち切りを pagehide だけに移す
// （pagehide は離脱が確定してから発火する）。
let unloadDialogsCanceled = false;
function cancelPendingDialogs() {
  if (unloadDialogsCanceled) return;
  unloadDialogsCanceled = true;
  const bindings = ['cancelNakoDialogs', 'cancelGonakoDialogs'];
  for (const name of bindings) {
    if (typeof window[name] !== 'function') continue;
    try {
      const pending = window[name]();
      if (pending && typeof pending.catch === 'function') pending.catch(() => {});
    } catch (e) {
      // ページを閉じる処理を妨げない
    }
  }
}
window.addEventListener('beforeunload', cancelPendingDialogs);
window.addEventListener('pagehide', cancelPendingDialogs);

// 入力欄の現在値を、なでしこ側のハンドル番号をキーにして {value, checked?} で集める。
// checked は checkbox・radio のときだけ付け、未選択(false)も必ず送る。
// value だけだと未選択でも "on" 等が残り、選択済みと区別できない (#355)。
function values() {
  const v = {};
  root.querySelectorAll('[data-gonako-handle]').forEach(e => {
    if (e.matches('input,textarea,select')) {
      const field = { value: e.value };
      if (e.matches('input[type="checkbox"], input[type="radio"]')) field.checked = e.checked;
      v[e.dataset.gonakoHandle] = field;
    }
  });
  return v;
}

// イベントも通常実行と同じポーリング経路に載せる。同期実行すると、
// ハンドラ内の『言う』がダイアログの応答を待つ一方、応答を返す画面は
// この関数の戻りを待ち続け、ウィンドウごと固まる（#59）。
// extra は payload へ足す専用フィールド（dropFiles: ドロップされたファイルの配列、key: 押されたキー名）。
// mousemove は高頻度なので集約する。送信中の同じハンドルの mousemove は
// 最新の引数だけ覚えて戻り、送信が終わったら最新分を1回だけ送る（中間の移動は捨てる）。
const moveBusy = new Set();
const movePending = new Map();
async function send(h, n, extra) {
  if (n !== 'mousemove') return sendNow(h, n, extra);
  if (moveBusy.has(h)) {
    movePending.set(h, [h, n, extra]);
    return;
  }
  moveBusy.add(h);
  try {
    await sendNow(h, n, extra);
  } finally {
    moveBusy.delete(h);
    const next = movePending.get(h);
    movePending.delete(h);
    if (next) send(...next);
  }
}

async function sendNow(h, n, extra) {
  const err = document.getElementById('gonako-error');
  const raw = await window.startNakoEvent(state.runId, Number(h), n, { values: values(), ...(extra || {}) });
  const st = typeof raw === 'string' ? JSON.parse(raw) : raw;
  if (st.error) {
    err.textContent = st.error;
    return;
  }
  const id = st.runId;
  for (;;) {
    const p = await window.pollNakoRun(id);
    const s = typeof p === 'string' ? JSON.parse(p) : p;
    if (s.operations && s.operations.length) apply(s.operations);
    if (s.dialog) {
      const a = await ask(s.dialog);
      await window.resolveNakoDialog(id, s.dialog.id, a.text, a.accepted);
      continue;
    }
    if (s.done) {
      const r = s.result || {};
      if (r.error) err.textContent = r.error;
      return;
    }
    await new Promise(x => setTimeout(x, 20));
  }
}

// なでしこ側から届いた画面操作を1つずつDOMに反映する。
function apply(ops) {
  const find = h => {
    const key = Number(h);
    const cached = elements.get(key);
    if (cached) return cached;
    const found = root.querySelector('[data-gonako-handle="' + h + '"]');
    if (found) elements.set(key, found);
    return found;
  };
  // text/html で中身を置き換える前に、旧子孫のキャッシュを捨てる(e自身は残す)。
  // DOM内の子孫はdata-gonako-handleで、生成直後で未接続の子孫はcontainsで拾う。
  const dropCachedDescendants = e => {
    const stale = new Set();
    e.querySelectorAll('[data-gonako-handle]').forEach(child => stale.add(child));
    for (const [handle, candidate] of elements) {
      if (candidate !== e && (stale.has(candidate) || e.contains(candidate))) elements.delete(handle);
    }
  };
  ops.forEach(o => {
    // ウィンドウのハンドル0はGo側のJSONでは省略される。
    if (o.type === 'listen' && Number(o.handle || 0) === 0 && o.event === 'drop') {
      if (root.dataset.gonakoWindowDrop) return;
      root.dataset.gonakoWindowDrop = '1';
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
            send(0, 'drop', { dropFiles: result.paths || [] });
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
        send(0, 'drop', { dropFiles: names });
      }, true);
      return;
    }
    if (o.type === 'create') {
      let e;
      if (o.tag === 'submit') {
        e = document.createElement('button');
        e.type = 'submit';
      } else {
        e = document.createElement(o.tag || 'div');
        if (o.tag === 'input') e.type = 'text';
      }
      e.dataset.gonakoHandle = String(o.handle);
      elements.set(Number(o.handle), e);
      e.classList.add('gonako-part');
      if (o.name) e.name = o.name;
      Object.entries(o.attributes || {}).forEach(([k, v]) => e.setAttribute(k, v));
      Object.entries(o.styles || {}).forEach(([k, v]) => e.style[k] = v);
      if (o.html) e.innerHTML = o.html;
      else if (e.matches('input,textarea,select')) e.value = o.text || '';
      else e.textContent = o.text || '';
      if (o.checked) e.checked = true;
      if (!o.detached) {
        const p = o.parent ? find(o.parent) : root;
        if (p) p.appendChild(e);
      }
      return;
    }
    const e = find(o.handle);
    if (!e) return;
    if (o.type === 'clear') {
      e.replaceChildren();
    } else if (o.type === 'append') {
      const p = o.parent ? find(o.parent) : root;
      if (p) p.appendChild(e);
    } else if (o.type === 'remove') {
      for (const [handle, candidate] of elements) {
        if (candidate === e || e.contains(candidate)) elements.delete(handle);
      }
      e.remove();
    } else if (o.type === 'text') {
      if (e.matches('input,textarea,select')) {
        e.value = o.text || '';
      } else {
        dropCachedDescendants(e);
        e.textContent = o.text || '';
      }
    } else if (o.type === 'html') {
      dropCachedDescendants(e);
      e.innerHTML = o.html || '';
    } else if (o.type === 'styles') {
      Object.entries(o.styles || {}).forEach(([k, v]) => e.style[k] = v);
    } else if (o.type === 'attributes') {
      Object.entries(o.attributes || {}).forEach(([k, v]) => e.setAttribute(k, v));
      // 操作済みのcheckboxはchecked属性を足しても状態が変わらないので、直接選択する。
      if (Object.prototype.hasOwnProperty.call(o.attributes || {}, 'checked')) e.checked = true;
    } else if (o.type === 'checked') {
      e.checked = !!o.checked;
    } else if (o.type === 'listen' && !e.dataset['gonakoEvent' + o.event]) {
      // 同じイベントを二重に登録しない
      e.dataset['gonakoEvent' + o.event] = '1';
      if (o.event === 'keydown') {
        // キー入力を受けられるよう、要素をフォーカス可能にする。
        if (!e.hasAttribute('tabindex')) e.tabIndex = 0;
        e.addEventListener('pointerdown', () => e.focus());
      }
      e.addEventListener(o.event, x => {
        if (o.event === 'submit') x.preventDefault();
        if (o.event === 'keydown') {
          // キャンバス上の矢印キーやスペースで画面がスクロールしないようにする。
          // 入力欄やテキストエリアでは、文字入力とカーソル移動を妨げない。
          const tag = (x.target && x.target.tagName || '').toLowerCase();
          const typing = tag === 'input' || tag === 'textarea' || (x.target && x.target.isContentEditable);
          if (!typing && ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', ' '].includes(x.key)) x.preventDefault();
          send(o.handle, o.event, { key: x.key });
          return;
        }
        if (['click', 'mousedown', 'mouseup', 'mousemove', 'mouseenter', 'mouseleave', 'wheel', 'dblclick', 'contextmenu'].includes(o.event)) {
          // 右クリックはブラウザのメニューを出さず、ゲームなどで使えるようにする。
          if (o.event === 'contextmenu') x.preventDefault();
          // 座標は「ハンドラを登録した要素」の左上が原点（offsetX は子要素基準になるので使わない）。
          const r = e.getBoundingClientRect();
          // 押したボタンはボタン操作のあるイベントだけ送る（mousemove等の button は常に0で紛らわしい）。
          const hasButton = ['mousedown', 'mouseup', 'click', 'dblclick', 'contextmenu'].includes(o.event);
          send(o.handle, o.event, { mouseX: x.clientX - r.left, mouseY: x.clientY - r.top, ...(hasButton ? { mouseButton: x.button } : {}), wheelDelta: x.deltaY || 0 });
          return;
        }
        send(o.handle, o.event);
      });
    } else if (o.type === 'canvas') {
      const drawing = o.canvas;
      const ctx = e.getContext('2d');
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
        ctx.clearRect(0, 0, e.width, e.height);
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
    } else if (o.type === 'focus') {
      e.focus();
    }
  });
}

// 画像処理は画面側で完了を待ち、既存の要求・応答経路でGo側へ結果を返す。
async function handleCanvasRequest(message) {
  try {
    const request = JSON.parse(message);
    const canvas = elements.get(Number(request.handle)) || root.querySelector(`[data-gonako-handle="${request.handle}"]`);
    if (!canvas || canvas.tagName !== 'CANVAS') throw new Error('描画先のキャンバスが見つかりません。');
    if (request.action === 'save') {
      return { text: canvas.toDataURL('image/png'), accepted: true };
    }
    const memory = request.action === 'memoryImage';
    if (!memory && request.action !== 'image') throw new Error('キャンバスの要求が不正です。');
    let image;
    let cache;
    if (memory) {
      cache = handleCanvasRequest.memoryImages ||= new Map();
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

// 『言う』『尋ねる』『二択』『ボタン選択』『リスト選択』のダイアログ。
// ネイティブの alert/prompt/confirm は WebView をブロックしてポーリングが
// 止まるので使わない。『ボタン選択』『リスト選択』のd.messageには
// {label, items} をJSON化したものが入っている（internal/guilib参照）。
function ask(d) {
  if (d.kind === 'canvas') return handleCanvasRequest(d.message);
  if (d.kind === 'buttons' || d.kind === 'list') return askChoice(d);
  if (d.kind === 'custom') return askCustom(d);
  return askPlain(d);
}

function askPlain(d) {
  return new Promise(resolve => {
    const overlay = document.getElementById('overlay');
    const input = document.getElementById('dialog-input');
    const cancel = document.getElementById('dialog-cancel');
    const ok = document.getElementById('dialog-ok');
    let composing = false;
    document.getElementById('dialog-close').style.display = 'none';
    document.getElementById('dialog-buttons').style.display = 'none';
    document.getElementById('dialog-list').style.display = 'none';
    document.getElementById('dialog-title').textContent =
      d.kind === 'prompt' ? '入力' : d.kind === 'confirm' ? '確認' : 'メッセージ';
    document.getElementById('dialog-message').textContent = d.message || '';
    input.style.display = d.kind === 'prompt' ? 'block' : 'none';
    input.value = '';
    cancel.style.display = d.kind === 'alert' ? 'none' : 'inline-block';
    ok.style.display = 'inline-block';
    overlay.style.display = 'flex';
    // 日本語入力の変換確定のEnterでダイアログを閉じてしまわないようにする
    input.oncompositionstart = () => { composing = true; };
    input.oncompositionend = () => { composing = false; };
    const done = (accepted) => {
      overlay.style.display = 'none';
      ok.onclick = null;
      cancel.onclick = null;
      input.onkeydown = null;
      input.oncompositionstart = null;
      input.oncompositionend = null;
      resolve({ text: d.kind === 'prompt' ? input.value : '', accepted });
    };
    ok.onclick = () => done(true);
    cancel.onclick = () => done(false);
    input.onkeydown = e => {
      if (e.isComposing || composing || e.keyCode === 229) return;
      if (e.key === 'Enter') done(true);
      else if (e.key === 'Escape') done(false);
    };
    (d.kind === 'prompt' ? input : ok).focus();
  });
}

function askChoice(d) {
  return new Promise(resolve => {
    let payload = {};
    try { payload = JSON.parse(d.message || '{}'); } catch (e) { payload = {}; }
    const items = Array.isArray(payload.items) ? payload.items : [];
    const isButtons = d.kind === 'buttons';

    const overlay = document.getElementById('overlay');
    const closeBtn = document.getElementById('dialog-close');
    const buttons = document.getElementById('dialog-buttons');
    const list = document.getElementById('dialog-list');
    const input = document.getElementById('dialog-input');
    const cancel = document.getElementById('dialog-cancel');
    const ok = document.getElementById('dialog-ok');

    document.getElementById('dialog-title').textContent = payload.label || (isButtons ? 'ボタン選択' : 'リスト選択');
    document.getElementById('dialog-message').textContent = '';
    input.style.display = 'none';
    closeBtn.style.display = 'inline-block';
    buttons.innerHTML = '';
    buttons.style.display = isButtons ? 'flex' : 'none';
    list.innerHTML = '';
    list.style.display = isButtons ? 'none' : 'block';
    items.forEach(label => {
      const opt = document.createElement('option');
      opt.value = label;
      opt.textContent = label;
      list.appendChild(opt);
    });
    if (!isButtons && items.length > 0) list.selectedIndex = 0;
    cancel.style.display = isButtons ? 'none' : 'inline-block';
    ok.style.display = isButtons ? 'none' : 'inline-block';
    overlay.style.display = 'flex';

    const done = (text, accepted) => {
      overlay.style.display = 'none';
      closeBtn.onclick = null;
      ok.onclick = null;
      cancel.onclick = null;
      buttons.innerHTML = '';
      document.removeEventListener('keydown', onKeyDown, true);
      resolve({ text, accepted });
    };
    function onKeyDown(e) {
      if (e.key === 'Escape') done('', false);
    }
    closeBtn.onclick = () => done('', false);
    ok.onclick = () => done(list.value, true);
    cancel.onclick = () => done('', false);
    document.addEventListener('keydown', onKeyDown, true);

    if (isButtons) {
      items.forEach(label => {
        const btn = document.createElement('button');
        btn.textContent = label;
        btn.onclick = () => done(label, true);
        buttons.appendChild(btn);
      });
    }
    (isButtons ? (buttons.querySelector('button') || closeBtn) : list).focus();
  });
}

// 『カスタムダイアログ表示』のダイアログ。d.messageには{html, items}を
// JSON化したものが入っている（internal/guilib のcmdCustomDialog参照）。
function askCustom(d) {
  return new Promise(resolve => {
    let payload = {};
    try { payload = JSON.parse(d.message || '{}'); } catch (e) { payload = {}; }
    const items = Array.isArray(payload.items) ? payload.items : [];

    const overlay = document.getElementById('overlay');
    const closeBtn = document.getElementById('dialog-close');
    const buttons = document.getElementById('dialog-buttons');
    const list = document.getElementById('dialog-list');
    const input = document.getElementById('dialog-input');
    const cancel = document.getElementById('dialog-cancel');
    const ok = document.getElementById('dialog-ok');

    document.getElementById('dialog-title').textContent = '';
    document.getElementById('dialog-message').innerHTML = payload.html || '';
    input.style.display = 'none';
    list.style.display = 'none';
    closeBtn.style.display = 'inline-block';
    cancel.style.display = 'none';
    ok.style.display = 'none';
    buttons.innerHTML = '';
    buttons.style.display = 'flex';
    overlay.style.display = 'flex';

    const done = (text, accepted) => {
      overlay.style.display = 'none';
      closeBtn.onclick = null;
      buttons.innerHTML = '';
      document.getElementById('dialog-message').innerHTML = '';
      document.removeEventListener('keydown', onKeyDown, true);
      resolve({ text, accepted });
    };
    function onKeyDown(e) {
      if (e.key === 'Escape') done('', false);
    }
    closeBtn.onclick = () => done('', false);
    document.addEventListener('keydown', onKeyDown, true);

    items.forEach(label => {
      const btn = document.createElement('button');
      btn.textContent = label;
      btn.onclick = () => done(label, true);
      buttons.appendChild(btn);
    });
    (buttons.querySelector('button') || closeBtn).focus();
  });
}

// 本体終了後もタイマーを発火させるポンプ (#528)。一定間隔で Go 側の
// タイマーを現在時刻まで進め、生まれた画面操作を反映する。
let pumpBusy = false;
function startPumpLoop() {
  if (typeof window.pumpNakoTimers !== 'function') return;
  setInterval(async () => {
    if (pumpBusy) return;
    pumpBusy = true;
    try {
      const raw = await window.pumpNakoTimers(runId);
      const started = typeof raw === 'string' ? JSON.parse(raw) : raw;
      if (!started || started.error || !started.runId) return;
      const id = started.runId;
      for (;;) {
        const p = await window.pollNakoRun(id);
        const s = typeof p === 'string' ? JSON.parse(p) : p;
        if (s.operations && s.operations.length) apply(s.operations);
        if (s.dialog) {
          const a = await ask(s.dialog);
          await window.resolveNakoDialog(id, s.dialog.id, a.text, a.accepted);
          continue;
        }
        if (s.done) {
          const r = s.result || {};
          if (r.error) document.getElementById('gonako-error').textContent = r.error;
          break;
        }
        await new Promise(x => setTimeout(x, 10));
      }
    } catch (_) {
      // 一時的な失敗は次の間隔で再試行する。
    } finally {
      pumpBusy = false;
    }
  }, 50);
}

// 出力と画面操作はポーリングのたびに届き、読まなければ消える。done を
// 見る前に必ず適用すること（→ AsyncRunStatus のコメント）。
async function run() {
  let out = '';
  for (;;) {
    const raw = await window.pollNakoRun(runId);
    const s = typeof raw === 'string' ? JSON.parse(raw) : raw;
    if (s.output) out += s.output;
    if (s.operations && s.operations.length) {
      apply(s.operations);
    }
    if (s.dialog) {
      const a = await ask(s.dialog);
      await window.resolveNakoDialog(runId, s.dialog.id, a.text, a.accepted);
      continue;
    }
    if (s.done) {
      const r = s.result || {};
      state = r;
      if (r.error) {
        document.getElementById('gonako-error').textContent = (out ? out + '\n' : '') + r.error;
      }
      // 表示や画面部品が無くても、ウィンドウは空のまま表示し続ける（#97）。
      // 起動直後に閉じてしまうと、意図した通りに動いているのか
      // 利用者に判別できないため。
      startPumpLoop();
      return;
    }
    await new Promise(x => setTimeout(x, 20));
  }
}

run();
