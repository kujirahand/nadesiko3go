// 両方のWebView画面がキャッシュを使い、メモリ画像に枠線を描かないことを確認する。
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const requests = JSON.parse(fs.readFileSync(0, 'utf8'));
(async () => {
  for (const [file, fn, end] of [
    ['app.js', 'showCanvasRequest', 'function showNakoDialog('],
    ['bundled/app.js', 'handleCanvasRequest', 'function ask('],
  ]) {
    const source = fs.readFileSync(path.join(__dirname, '../ui', file), 'utf8');
    const start = source.indexOf('async function ' + fn + '(');
    const stop = source.indexOf(end, start);
    assert.ok(start >= 0 && stop > start);
    let loads = 0;
    const draws = [], transforms = [];
    const ctx = {
      save() {}, restore() {}, setTransform(...m) { transforms.push(m); },
      drawImage(img, ...xy) { assert.ok(img.loaded); draws.push([img.number, xy]); },
      strokeRect() { assert.fail('メモリ画像に枠線が付いた'); },
    };
    const canvas = { tagName: 'CANVAS', getContext: () => ctx };
    const elements = new Map([[1,canvas],[2,canvas]]);
    const uri = { querySelector: () => null };
    const context = vm.createContext({
      elements, guiElements: elements, root: uri, windowPreview: uri,
      Image: class {
        naturalWidth = 2; naturalHeight = 2;
        set src(v) {
          assert.match(v, /^data:image\/png;base64,/);
          this.number = ++loads;
          setImmediate(() => { this.loaded = true; this.onload(); });
        }
      },
    });
    vm.runInContext(source.slice(start, stop) + '\nthis.handler=' + fn, context);
    for (const [i, request] of requests.entries()) {
      const r = await context.handler(JSON.stringify(request));
      assert.equal(r.accepted, true);
      assert.equal(r.text, i === 0 || i === 3 ? 'cache-miss' : '');
    }
    assert.equal(loads, 2);
    assert.deepEqual(draws, [[1,[0,0]],[1,[5,5,6,6]],[2,[2,2]]]);
    assert.deepEqual(transforms, [[2,0,0,3,10,20],[2,0,0,3,10,20]]);
  }
})().catch(err => { console.error(err); process.exit(1); });
