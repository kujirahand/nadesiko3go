# AST・IR・パーサーの設計

構文解析からIR（直列化可能なバイトコード）までの設計をまとめたドキュメントです。
設計の基準はリポジトリ直下の `AGENTS.md` で、本ドキュメントはそこからIRに
関する節を独立させたものです。

パイプライン全体は次のパッケージで構成されます（→ AGENTS.md 3節）。

```text
prepare（前処理） → lexer（字句解析） → indent/dncl（構文変換） → parser（構文解析、ASTを作る） → compiler（AST→IR） → vm（IR実行）
```

---

## 1. IR --- 最重要の設計境界

現行のASTは `meta` に実際のJS関数（`FuncListItem.fn`）を持つため直列化できません。
Go版では**バージョン付きの直列化可能IR**を新規に定義します。

```go
// internal/ir
type Program struct {
    Version   int          // IRのバージョン
    Consts    []Const      // 定数プール
    Funcs     []Func       // 関数（無名関数を含む）
    Main      int          // エントリのFuncインデックス
    Sources   []SourceFile // ソースファイル
    Positions []SourcePos  // 命令から参照するソース位置
}

type Func struct {
    Name    string
    Params  []Param    // 助詞を含む
    NumVars int
    Code    []Inst
    Async   bool       // 効果情報
    Pure    bool
}

type Inst struct {
    Op   Op
    A, B int
    Pos  int   // Positionsのインデックス
}
```

**VMは値スタック方式**にします。式の評価はオペランドスタックで行い、
ローカル変数は `Func.NumVars` 個のスロット配列（`A` に添字）で持ちます。
レジスタ方式にしないのは、Goソース生成（→ `docs/gogen.md`）でスタックの
上げ下げをそのままGoの一時変数に落とせるからです。

`Inst` のオペランドは `A` / `B` の2つだけなので、**可変長のものは
「個数を `B` に持ち、実体はスタックに積む」**規約で表します。

```text
CallFunc   A=stdlibの関数ID   B=引数の個数   … 引数はスタックに左から積まれている
CallUser   A=Funcのインデックス B=引数の個数
MakeArray  A=未使用           B=要素数
MakeDict   A=未使用           B=キーと値の組数
LoadConst  A=Constsの添字
LoadVar / StoreVar  A=ローカルスロット番号
Jump / JumpIfFalse  A=飛び先のCode添字
```

守ること。

- **命令は名前ではなくIDで参照**する（`stdlib` の関数テーブルの添字）
- `Async` / `Pure` などの**効果情報をIRに持たせる**。VMもGoコード生成も両方使う
- **ソース位置を必ず持つ。** `Inst.Pos` から `SourcePos`、さらに `SourceFile` を
  参照してファイル名・行を復元する。エラー文面の行番号が互換対象なので落とせない
  （→ `docs/compat.md`）。列は互換対象ではない（fixtureの `error` は
  `{type, line, message}` のみ）が、`SourcePos` には診断用に持たせてよい
- IRのバージョンを上げたら、古いバイトコードは読めないと明示的に拒否する

**IRからGoソースを生成できる粒度に保つ**ことを、設計レビューの観点に入れます
（→ `docs/gogen.md`）。

---

## 2. VMの速さについて

`internal/vm/bench_test.go` に、性質の違う3つの計測があります。

```bash
go test ./internal/vm/ -run XXX -bench . -benchtime 200x
```

- `BenchmarkLoop` --- 命令のディスパッチと演算子。**実行中のアロケーションはゼロ**
- `BenchmarkRecursion` / `BenchmarkCalls` --- 呼び出し1回あたりの費用。
  フレーム・ローカル・セルの確保がここに出る

速くしようとする前に、必ずこれを取ってください。プロファイルを見ずに
直すと、たいてい「速くなったつもり」で終わります（実際、演算子を
`internal/ops` へ切り出したとき、中継メソッドを1段挟んだだけで測れるほど
遅くなりました）。

呼び出しは1回あたり3アロケーション（フレーム・ローカルのスライス・
セルのまとめ確保）まで減らしてあります。これ以上減らすにはフレームの
使い回しが要りますが、クロージャに捕まったセルを使い回すと壊れるので、
`OpMakeFunc` を持たない関数に限る、といった条件が要ります。

ループ側はディスパッチ(約40%)とスタック操作(約23%)で大半が決まります。
ここはスーパー命令を1つ入れて縮めました（`internal/compiler/peephole.go`。
`Load`+`Load`+`Binary` → `OpBinaryAt`）。IRのバージョンを2に上げ、検証器と
gogenにも同じ命令を足してあります。`BenchmarkLoop` が-17%、`BenchmarkCalls`
が-3%。

このとき、被演算子の取得を `operandAt` という小さなメソッドに切り出した版も
測りましたが、**その1段だけで改善分がほぼ消えました**（-17%が-2%になった）。
`internal/vm/run.go` の `OpBinaryAt` を展開したまま置いてあるのはそのためです。
`internal/ops` を切り出したときと同じ現象で、ディスパッチループの中では
中継を1段挟むだけで測れるほど効きます。

IRバージョン9で、融合命令の取得元にシステム値（`ir.SrcSpecial`。『回数』
『引数』など）を加え、`Load;Binary` → `OpBinaryWith`、
`Load;Binary;StoreLocal` → `OpBinaryWithStoreLocal`、`Load;StoreLocal` →
`OpCopyToLocal` をまとめるようにしました（Mandelbrot -20%）。命令列を走査して
システム値を読む関数を調べるときは、融合命令の中に隠れた読み出しも拾うよう
`ir.ReadsSpecial` を使ってください。gogen はこれらを `internal/gogen/unfuse.go`
でまとめる前の並びに戻してから型推論するので、型推論は新しい融合命令を
知らなくてかまいません。

入れ子の関数呼び出しの後始末（フレームの返却・深さ・現在フレーム）は、
`defer` を使わず戻る直前に行います（`callClosure`）。実行時エラーで途中を
抜けると後始末が飛ばされるので、エラーを受け止めて実行を続ける場所
（`protect`・`CallFunc`・`InvokeCommand`・gogen の `exec`・`Run`・
`runDynamicMain`）は、入口で
`CallState` を取り、受け止めたら `RestoreCallState` で戻します。新しく
`recover` する場所を作るときも同じようにしてください。

## 3. 字句解析と診断メッセージの速さ

Issue #320 では、残りのソース全体の文字数をトークンごとに数える処理と、
識別子・診断用トークン列の逐次文字列連結を改善しました。
ソース位置は消費した接頭辞のrune数を累積し、識別子は元ソースから切り出し、
診断用の連結には `strings.Builder` / `strings.Join` を使います。
`Offset` / `Length` は引き続きrune単位です。

再計測は次のコマンドで行えます。各ケースの規模を倍にして、
実行時間や割り当て量が二乗で増えないかを確認します。

```bash
go test ./internal/lexer -run '^$' -bench 'Benchmark(TokenizeManyStatements|TokenizeLongWord|LongWord|TypesString)$' -benchmem -benchtime=200ms -count=1
```

macOS / Apple M4での参考値（2026-10-11、各4,000件）は次の通りです。
短時間の計測なので、絶対値にはばらつきがあります。

| ケース | 修正前 | 修正後 | 修正前の割り当て量 | 修正後の割り当て量 |
| --- | ---: | ---: | ---: | ---: |
| `変数=1を表示` の4,000文 | 1,243 ms | 70 ms | 15 MB | 15 MB |
| `あア` を4,000回繰り返した識別子 | 14.8 ms | 6.9 ms | 103 MB | 約3 KB |
| 4,000トークンの種類を連結 | 9.1 ms | 0.035 ms | 84 MB | 85 KB |

長い識別子では、割り当て量の削減が主な効果です。表の値は
`BenchmarkLongWord` による識別子パーサ単体の計測です。
`BenchmarkTokenizeLongWord` では、トークン作成や送り仮名の省略を含む
`Tokenize` 経由の実行時間と割り当て量を確認できます。

`internal/lexer/performance_test.go` に、日本語・絵文字・助詞・単位・
コメント・埋め込み式・単語の切り戻しを含む位置情報の回帰テストもあります。
実行時の配列や文字列命令の計測は、それぞれのパッケージのベンチマークを使います。

## 4. 値を返す「もし」式（#322）

本家 nadesiko3 の PR #2612（#2591）に合わせ、`もし` を値として使えます。

```nako3
猫愛嬌は、もし家猫なら5、違えば2。
((もし家猫なら5、違えば2)+10)を表示
```

- パーサー: `internal/parser/ifexpr.go`（`yIFExpression`）。`yValue` の先頭で `もし` を見て呼ぶ。
  `ast.IfExpr`（`if_expr`）の `Blocks` は `[条件, 真の分岐, 偽の分岐]`。
- 分岐は代入・宣言・関数呼び出し・値の式のみ。末尾は値を返す式が必須で、`違えば` も必須。
  どちらかの分岐が複数行なら `ここまで` で閉じる（両分岐が単行なら付けない）。
- コンパイラ: `compileIfExpr`（`internal/compiler/expr.go`）。条件を1回評価し、選んだ分岐の
  途中の文は結果を捨て、末尾の式だけをスタックに残す。IR・VM・gogenは変更不要。
- 従来の `A=もし…ならば…ここまで`（違えばなし）は、もし式として扱うためエラーになる。

## 5. 条件式内の関数呼び出しと「ずっと」構文（#526・#527）

`もし` の条件には、助詞付きの関数呼び出しと比較演算子を直接書けます。
`もし、Aの要素数 = 2 ならば` と `もし、Aの要素数が2ならば` は、
どちらも要素数が2と等しいかを判定します。`でなければ` による否定や、
値を返す「もし」式でも利用できます。

等号比較を繰り返しの条件に書く場合は、本家の
[「ずっと」構文の仕様](https://github.com/kujirahand/nadesiko3/issues/2694)
に合わせ、先頭に `ずっと` を付けます。

```nako3
N = 0
ずっと、N = 0 の間
　「実行」を表示
　N = 1
ここまで
```

この例は「実行」を1回表示します。条件の `=` は比較として解析します。
`ずっとN＝0の間` のような空白なしの記法、`間繰り返す`・`間ここから`、
インデント構文にも対応します。`ずっと` は構文のキーワードになります。
従来の代入文や `〜の間` の解析は維持するため、等号比較を使うループでは
`ずっと` を明示してください。

パーサーは既存の `ast.While` を生成し、`抜ける`・`続ける`・入れ子は
従来のループと共通の処理で実行します。
