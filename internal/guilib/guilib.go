package guilib

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
	"github.com/webview/webview_go"
)

// Plugin is the GUI command set for WebView and native dialog operations.
type Plugin struct {
	dialogs fileDialogs
	screen  *Screen
	windows WindowController
	images  CanvasImageSource

	// DOMスキン設定だけを使うプログラムでは、VMが『DOMスキン』用の
	// 記憶領域を作らないことがあるため、選択中の名前を控えておく。
	domSkinMu sync.Mutex
	domSkin   string
	// システム変数『DOMスキン』が使えるかどうかの判定結果。
	domSkinProbed bool
	domSkinUsable bool

	// システム変数『DOM親要素』が使えるかどうかの判定結果。→ domParentVarUsable
	domParentMu     sync.Mutex
	domParentProbed bool
	domParentUsable bool
}

// New creates a new guilib plugin instance.
func New() *Plugin {
	return &Plugin{dialogs: nativeFileDialogs(), screen: NewScreen()}
}

// NewWithScreen creates a plugin that writes GUI commands to screen.
func NewWithScreen(screen *Screen) *Plugin {
	if screen == nil {
		screen = NewScreen()
	}
	return &Plugin{dialogs: nativeFileDialogs(), screen: screen}
}

// NewWithScreenAndWindow は画面モデルとネイティブウィンドウを接続したプラグインを返す。
// WindowControllerを差し替え可能にして、テストでは実ウィンドウを開かない。
func NewWithScreenAndWindow(screen *Screen, windows WindowController) *Plugin {
	plugin := NewWithScreen(screen)
	plugin.windows = windows
	return plugin
}

// FuncList returns the command signatures for parser and lexer.
func (p *Plugin) FuncList() lexer.FuncList {
	list := lexer.FuncList{}
	list["ドロップファイル"] = &lexer.FuncItem{Name: "ドロップファイル", Type: "const", Value: value.ArrayValue(value.NewArray())} // @ウィンドウへドロップされたファイル一覧の変数です // @ドロップファイル
	list["マウスX"] = &lexer.FuncItem{Name: "マウスX", Type: "const", Value: 0}                                          // @マウスイベント発生時の対象部品の左上を原点とするマウスのX座標です // @まうすX
	list["マウスY"] = &lexer.FuncItem{Name: "マウスY", Type: "const", Value: 0}                                          // @マウスイベント発生時の対象部品の左上を原点とするマウスのY座標です // @まうすY
	list["押ボタン"] = &lexer.FuncItem{Name: "押ボタン", Type: "const", Value: ""}                                         // @マウスイベントで押されたボタン(左/中央/右)を保持する変数です。プログラムでは『押したボタン』と書く // @おしぼたん
	list["マウスホイール値"] = &lexer.FuncItem{Name: "マウスホイール値", Type: "const", Value: 0}                                  // @マウスホイールイベントの回転量です // @まうすほいーるち
	list["フォーム値"] = &lexer.FuncItem{Name: "フォーム値", Type: "const", Value: ""}                                       // @フォームから取得した値を保持するシステム変数です // @フォームあたい
	list["フォームチェック"] = &lexer.FuncItem{Name: "フォームチェック", Type: "const", Value: value.DictValue(value.NewDict())}   // @フォームのチェック状態を保持する辞書変数です // @フォームチェック
	list["DOM親要素"] = &lexer.FuncItem{Name: "DOM親要素", Type: "const", Value: 0}                                      // @DOM操作の親要素番号を保持するシステム変数です // @DOMおやようそ
	list["DOMスキン"] = &lexer.FuncItem{Name: "DOMスキン", Type: "const", Value: ""}                                     // @DOM部品に使うスキン名を保持するシステム変数です // @DOMスキン
	list["DOMスキン辞書"] = &lexer.FuncItem{Name: "DOMスキン辞書", Type: "const", Value: value.DictValue(value.NewDict())}   // @DOM部品のスキン定義を保持する辞書変数です // @DOMスキンじしょ
	domOptions := value.NewDict()
	domOptions.Set("自動改行", value.Bool(false))
	domOptions.Set("テーブルヘッダ", value.Bool(true))
	domOptions.Set("テーブル背景色", value.ArrayValue(value.NewArray(
		value.String("#AA4040"), value.String("#ffffff"), value.String("#fff0f0"),
	)))
	domOptions.Set("テーブル数値右寄せ", value.Bool(true))
	list["DOM部品オプション"] = &lexer.FuncItem{Name: "DOM部品オプション", Type: "const", Value: value.DictValue(domOptions)} // @DOM部品の表示オプションを保持する辞書変数です // @DOMぶひんオプション
	list["母艦"] = &lexer.FuncItem{Name: "母艦", Type: "const", Value: MotherWindowHandle}                          // @gonako-gui 本体のメインウィンドウを表す値です // @ぼかん
	stdlib.AddCommands(list, p.commands(), false)
	return list
}

// Impls returns the command implementation map.
func (p *Plugin) Impls() map[string]stdlib.Impl {
	return stdlib.CommandImpls(p.commands())
}

func (p *Plugin) commands() map[string]stdlib.Command {
	return map[string]stdlib.Command{
		"ファイルドロップ時": { // @ウィンドウへのファイルドロップ時に実行する関数を登録する // @ふぁいるどろっぷじ
			Josi: [][]string{{"の", "を"}},
			Fn:   p.cmdOnFileDrop,
		},
		"HTML表示": { // @HTML文字列をウィンドウ画面に追加する // @HTMLひょうじ
			Josi:       [][]string{{"を", "と"}},
			ReturnNone: true,
			Fn:         p.cmdDisplayHTML,
		},
		"二択": {
			Josi: [][]string{{"で", "の", "と", "を"}},
			Fn:   p.cmdConfirm,
		},
		"ボタン選択": { // @候補配列からボタンを選ばせて選んだ文字列を返す。[x]で閉じると空文字列を返す // @ぼたんせんたく
			Josi: [][]string{{"の"}},
			Fn:   p.cmdButtonChoice,
		},
		"リスト選択": { // @候補配列からリストで選ばせて選んだ文字列を返す。キャンセルまたは[x]で閉じると空文字列を返す // @りすとせんたく
			Josi: [][]string{{"の"}},
			Fn:   p.cmdListChoice,
		},
		"カスタムダイアログ表示": { // @HTML文字列AとボタンラベルBの配列からモーダルダイアログを表示し、押されたボタンのラベルを返す。[x]で閉じると空文字列を返す // @かすたむだいあろぐひょうじ
			Josi: [][]string{{"で"}, {"を", "の"}},
			Fn:   p.cmdCustomDialog,
		},
		"DOM親要素設定": { // @DOM部品を追加する親要素を指定して、その要素を返す // @DOMおやようそせってい
			Josi: [][]string{{"に", "へ"}},
			Fn:   p.cmdSetDOMParent,
		},
		"DOM親部品設定": { // @DOM親要素設定と同じ // @DOMおやぶひんせってい
			Josi: [][]string{{"に", "へ"}},
			Fn:   p.cmdSetDOMParentAlias,
		},
		"DOM部品作成": { // @タグ名のDOM部品を現在の親要素へ追加してハンドルを返す // @DOMぶひんさくせい
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateDOMPart,
		},
		"DOMスキン設定": { // @「ボタン作成」「エディタ作成」などで適用するスキンを指定する // @DOMすきんせってい
			Josi:       [][]string{{"を", "に", "の"}},
			ReturnNone: true,
			Fn:         p.cmdSetDOMSkin,
		},
		"DOM要素作成": { // @画面へ未接続のTAG要素を作成してハンドルを返す // @DOMようそさくせい
			Josi: [][]string{{"の", "を"}},
			Fn:   p.cmdCreateDOMElement,
		},
		"DOM部品削除": { // @指定したDOM部品と子要素を削除する // @DOMぶひんさくじょ
			Josi:       [][]string{{"の", "を"}},
			ReturnNone: true,
			Fn:         p.cmdRemoveDOMPart,
		},
		"ラベル作成": {
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateLabel,
		},
		"エディタ作成": {
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateEditor,
		},
		"テキストエリア作成": { // @テキストの値を持つtextarea要素を追加してハンドルを返す // @てきすとえりあさくせい
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateTextArea,
		},
		"ボタン作成": {
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateButton,
		},
		"送信ボタン作成": {
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateSubmit,
		},
		"フォーム作成": {
			Josi: [][]string{{"で", "の"}, {"を"}},
			Fn:   p.cmdCreateForm,
		},
		"キャンバス作成": { // @大きさ[幅,高さ]のcanvas要素を追加してハンドルを返す // @きゃんばすさくせい
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateCanvas,
		},
		"キャンバス線太設定": { // @canvasごとの描画の線の太さを0より大きい数値で設定する // @きゃんばすせんふとせってい
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetStyle("キャンバス線太設定", "width"),
		},
		"キャンバス線色設定": { // @canvasごとの描画の既定線色をCSS色で設定する // @きゃんばすせんいろせってい
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetStyle("キャンバス線色設定", "stroke"),
		},
		"キャンバス塗色設定": { // @canvasごとの矩形・円の塗りつぶし色をCSS色で設定する // @きゃんばすぬりいろせってい
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetStyle("キャンバス塗色設定", "fill"),
		},
		"キャンバス線描画": { // @canvasへ座標[X1,Y1,X2,Y2]の直線を設定した線色・線太で描画する // @きゃんばすせんびょうが
			Josi:       [][]string{{"の"}, {"へ", "に"}},
			ReturnNone: true,
			Fn:         p.canvasDraw("キャンバス線描画", "line", 4),
		},
		"キャンバス矩形描画": { // @canvasへ矩形[X,Y,幅,高さ]を設定した塗色・線色・線太で描画する // @きゃんばすくけいびょうが
			Josi:       [][]string{{"の"}, {"へ", "に"}},
			ReturnNone: true,
			Fn:         p.canvasDraw("キャンバス矩形描画", "rect", 4),
		},
		"キャンバス円描画": { // @canvasへ円[中心X,中心Y,半径]を設定した塗色・線色・線太で描画する // @きゃんばすえんびょうが
			Josi:       [][]string{{"の"}, {"へ", "に"}},
			ReturnNone: true,
			Fn:         p.canvasDraw("キャンバス円描画", "circle", 3),
		},
		"キャンバス楕円描画": { // @楕円を中心・半径とオプションの弧で描画する // @きゃんばすだえんびょうが
			Josi:       [][]string{{"の"}, {"へ", "に"}},
			ReturnNone: true,
			Fn:         p.canvasDraw("キャンバス楕円描画", "ellipse", 0),
		},
		"キャンバス多角形描画": { // @座標の配列から閉じた多角形を描画する // @きゃんばすたかっけいびょうが
			Josi:       [][]string{{"の"}, {"へ", "に"}},
			ReturnNone: true,
			Fn:         p.canvasDraw("キャンバス多角形描画", "polygon", 0),
		},
		"キャンバスフォント設定": { // @キャンバスごとの文字サイズまたはCSSフォントを設定する // @きゃんばすふぉんとせってい
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetStyle("キャンバスフォント設定", "font"),
		},
		"キャンバス文字描画": { // @座標[X,Y]に指定した文字列を描画する // @きゃんばすもじびょうが
			Josi:       [][]string{{"の"}, {"へ", "に"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasDraw("キャンバス文字描画", "text", 2),
		},
		"キャンバス描画起点設定": { // @座標変換に[X,Y]の平行移動を追加する // @きゃんばすびょうがきてんせってい
			Josi:       [][]string{{"の"}, {"へ", "に"}},
			ReturnNone: true,
			Fn:         p.canvasSetTransform("キャンバス描画起点設定", "translate"),
		},
		"キャンバス描画回転": { // @座標変換に度単位の回転を追加する // @きゃんばすびょうがかいてん
			Josi:       [][]string{{"に", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetTransform("キャンバス描画回転", "rotate"),
		},
		"キャンバス描画拡大": { // @座標変換に[横倍率,縦倍率]を追加する // @きゃんばすびょうがかくだい
			Josi:       [][]string{{"に", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetTransform("キャンバス描画拡大", "scale"),
		},
		"キャンバス描画変換マトリクス設定": { // @座標変換を6要素の行列で置き換える // @きゃんばすびょうがへんかんまとりくすせってい
			Josi:       [][]string{{"に", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetTransform("キャンバス描画変換マトリクス設定", "set"),
		},
		"キャンバス描画変換マトリクス追加": { // @現在の座標変換に6要素の行列を右から掛ける // @きゃんばすびょうがへんかんまとりくすついか
			Josi:       [][]string{{"に", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.canvasSetTransform("キャンバス描画変換マトリクス追加", "multiply"),
		},
		"キャンバス画像描画": { // @canvasへ画像ファイルまたはメモリ上の画像IDを座標[X,Y]または[X,Y,幅,高さ]で描画する // @きゃんばすがぞうびょうが
			Josi:       [][]string{{"に", "へ"}, {"を"}, {"で"}},
			ReturnNone: true,
			Fn:         p.cmdCanvasImageDraw,
		},
		"キャンバス画像保存": { // @canvasの描画内容をPNG・JPEG・GIFファイルへ保存する // @きゃんばすがぞうほぞん
			Josi:       [][]string{{"を", "の"}, {"に", "へ"}},
			ReturnNone: true,
			Fn:         p.cmdCanvasImageSave,
		},
		"キャンバス消去": { // @canvasの描画内容を全て消して透明にする // @きゃんばすしょうきょ
			Josi:       [][]string{{"を", "の"}},
			ReturnNone: true,
			Fn:         p.canvasDraw("キャンバス消去", "clear", 0),
		},
		"キャンバス状態保存": { // @キャンバスごとの描画状態（変換・線色・線太・塗色・フォント）を保存する // @きゃんばすじょうたいほぞん
			Josi:       [][]string{{"を", "の"}},
			ReturnNone: true,
			Fn:         p.canvasStateOp("キャンバス状態保存", false),
		},
		"キャンバス状態復元": { // @キャンバス状態保存で保存した描画状態を復元する // @きゃんばすじょうたいふくげん
			Josi:       [][]string{{"を", "の"}},
			ReturnNone: true,
			Fn:         p.canvasStateOp("キャンバス状態復元", true),
		},
		"画像作成": { // @URLを指定したimg要素を追加してハンドルを返す // @がぞうさくせい
			Josi: [][]string{{"の", "から"}},
			Fn:   p.cmdCreateImage,
		},
		"改行作成": { // @br要素を追加してハンドルを返す // @かいぎょうさくせい
			Josi: [][]string{},
			Fn:   p.cmdCreateBreak,
		},
		"チェックボックス作成": { // @ラベル付きチェックボックスを追加してinput要素のハンドルを返す // @ちぇっくぼっくすさくせい
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateCheckbox,
		},
		"セレクトボックス作成": { // @配列の選択肢を持つselect要素を追加してハンドルを返す // @せれくとぼっくすさくせい
			Josi: [][]string{{"の"}},
			Fn:   p.cmdCreateSelect,
		},
		"セレクトボックスアイテム設定": { // @select要素の選択肢を配列の内容へ差し替える // @せれくとぼっくすあいてむせってい
			Josi:       [][]string{{"を"}, {"へ", "に"}},
			ReturnNone: true,
			Fn:         p.cmdSetSelectItems,
		},
		"色選択ボックス作成": { // @input[type=color]要素を追加してハンドルを返す // @いろせんたくぼっくすさくせい
			Josi: [][]string{},
			Fn:   p.cmdCreateColorInput,
		},
		"日付選択ボックス作成": { // @input[type=date]要素を追加してハンドルを返す // @ひづけせんたくぼっくすさくせい
			Josi: [][]string{},
			Fn:   p.cmdCreateDateInput,
		},
		"パスワード入力エディタ作成": { // @初期値を持つinput[type=password]要素を追加してハンドルを返す // @ぱすわーどにゅうりょくえでぃたさくせい
			Josi: [][]string{{"の", "で"}},
			Fn:   p.cmdCreatePasswordInput,
		},
		"値指定バー作成": { // @範囲[最小,最大,値]のinput[type=range]要素を追加してハンドルを返す // @あたいしていばーさくせい
			Josi: [][]string{{"の", "で"}},
			Fn:   p.cmdCreateRangeInput,
		},
		"テキスト設定": {
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetText,
		},
		"テキスト取得": {
			Josi: [][]string{{"の", "から"}},
			Fn:   p.cmdGetText,
		},
		"チェック設定": { // @checkbox・radioの選択状態を真偽で設定する。radioを選ぶと同じform内の同名radioは外れる // @ちぇっくせってい
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetChecked,
		},
		"チェック取得": { // @checkbox・radioの選択状態を真偽で返す // @ちぇっくしゅとく
			Josi: [][]string{{"の", "から"}},
			Fn:   p.cmdGetChecked,
		},
		"DOMスタイル一括設定": {
			Josi:       [][]string{{"に", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetStyles,
		},
		"DOM属性設定": {
			Josi:       [][]string{{"の"}, {"に", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetAttribute,
		},
		"DOM属性一括設定": { // @画面部品に辞書で指定した属性を一括設定する // @DOMぞくせいいっかつせってい
			Josi:       [][]string{{"に", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetAttributes,
		},
		"DOM要素ID取得": {
			Josi: [][]string{{"の", "を"}},
			Pure: true,
			Fn:   p.cmdGetElementByID,
		},
		"DOM要素取得": {
			Josi: [][]string{{"の", "を"}},
			Pure: true,
			Fn:   p.cmdGetElement,
		},
		"DOM要素全取得": {
			Josi: [][]string{{"の", "を"}},
			Pure: true,
			Fn:   p.cmdGetAllElements,
		},
		"DOMテキスト取得": {
			Josi: [][]string{{"の", "から"}},
			Pure: true,
			Fn:   p.cmdGetText,
		},
		"DOMテキスト変更": { // @画面部品のテキストを変更する // @DOMてきすとへんこう
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetText,
		},
		"DOMテキスト設定": {
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetText,
		},
		"HTML取得": {
			Josi: [][]string{{"の", "から"}},
			Pure: true,
			Fn:   p.cmdGetHTML,
		},
		"HTML変更": { // @画面部品のHTMLを変更する // @HTMLへんこう
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetHTML,
		},
		"HTML設定": {
			Josi:       [][]string{{"に", "の", "へ"}, {"を"}},
			ReturnNone: true,
			Fn:         p.cmdSetHTML,
		},
		"DOM注目": { // @画面部品にフォーカスしてカーソルを移動する // @DOMちゅうもく
			Josi:       [][]string{{"を", "へ", "に"}},
			ReturnNone: true,
			Fn:         p.cmdFocus,
		},
		"注目": {
			Josi:       [][]string{{"を", "へ", "に"}},
			ReturnNone: true,
			Fn:         p.cmdFocus,
		},
		"クリック時": {
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnClick,
		},
		"キー押下時": { // @画面部品でキーが押された時に実行する処理を登録する。押されたキーは『押下キー』で参照できる // @きーおうかじ
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnKeyDown,
		},
		"マウス押時": { // @画面部品でマウスのボタンが押された時に実行する処理を登録する。座標は『マウスX』『マウスY』、ボタンは『押したボタン』で参照できる // @まうすおすとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseDown,
		},
		"マウス押した時": { // @「マウス押時」の別名 // @まうすおしたとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseDown,
		},
		"マウス離時": { // @画面部品でマウスのボタンが離された時に実行する処理を登録する。座標は『マウスX』『マウスY』、ボタンは『押したボタン』で参照できる // @まうすはなすとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseUp,
		},
		"マウス離した時": { // @「マウス離時」の別名 // @まうすはなしたとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseUp,
		},
		"マウス移動時": { // @画面部品の上でマウスが移動した時に実行する処理を登録する。座標は『マウスX』『マウスY』で参照できる // @まうすいどうとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseMove,
		},
		"マウス移動した時": { // @「マウス移動時」の別名 // @まうすいどうしたとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseMove,
		},
		"マウス入時": { // @画面部品にマウスが入った時に実行する処理を登録する。座標は『マウスX』『マウスY』で参照できる // @まうすはいるとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseEnter,
		},
		"マウス入った時": { // @「マウス入時」の別名 // @まうすはいったとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseEnter,
		},
		"マウス出時": { // @画面部品からマウスが出た時に実行する処理を登録する。座標は『マウスX』『マウスY』で参照できる // @まうすでるとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseLeave,
		},
		"マウス出た時": { // @「マウス出時」の別名 // @まうすでたとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnMouseLeave,
		},
		"マウスホイール時": { // @画面部品の上でマウスホイールが回された時に実行する処理を登録する。回転量は『マウスホイール値』で参照できる // @まうすほいーるとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnWheel,
		},
		"ダブルクリック時": { // @画面部品がダブルクリックされた時に実行する処理を登録する。座標は『マウスX』『マウスY』で参照できる // @だぶるくりっくとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnDblClick,
		},
		"ダブルクリックした時": { // @「ダブルクリック時」の別名 // @だぶるくりっくしたとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnDblClick,
		},
		"右クリック時": { // @画面部品が右クリックされた時に実行する処理を登録する。ブラウザの右クリックメニューは表示しない // @みぎくりっくとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnContextMenu,
		},
		"右クリックした時": { // @「右クリック時」の別名 // @みぎくりっくしたとき
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnContextMenu,
		},
		"変更時": {
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnChange,
		},
		"フォーム送信時": {
			Josi:       [][]string{{"で"}, {"を", "の"}},
			ReturnNone: true,
			Fn:         p.cmdOnSubmit,
		},
		"ファイル選択": { // @指定した拡張子（「*.jpg;*.png」のように「;」区切りで複数指定可）のファイルをOS標準ダイアログで選択してパスを返す // @ふぁいるせんたく
			Josi: [][]string{{"の"}},
			Fn:   p.cmdSelectFile,
		},
		"保存ファイル選択": { // @指定した拡張子の保存先をOS標準ダイアログで選択してパスを返す // @ほぞんふぁいるせんたく
			Josi: [][]string{{"の"}},
			Fn:   p.cmdSelectSaveFile,
		},
		"フォルダ選択": { // @指定したフォルダを開始位置としてOS標準ダイアログでフォルダを選択しパスを返す // @ふぉるだせんたく
			Josi: [][]string{{"で", "から", "の"}},
			Fn:   p.cmdSelectFolder,
		},
		"ウィンドウ作成": { // @オプション設定（タイトル・サイズ等）とURLまたはHTMLコードからWebViewウィンドウを作成して表示する // @うぃんどうさくせい
			Josi:       [][]string{{"で", "による"}, {"の", "を", "から"}},
			ReturnNone: true,
			Fn:         p.cmdCreateWindow,
		},
		"ウィンドウ変更": { // @設定辞書で指定したウィンドウのサイズ・位置・状態などを変更する // @うぃんどうへんこう
			Josi:       [][]string{{"で", "に"}, {"の", "を"}},
			ReturnNone: true,
			Fn:         p.cmdChangeWindow,
		},
		"ウィンドウ取得": { // @指定したウィンドウのサイズ・位置・状態などを辞書で返す // @うぃんどうしゅとく
			Josi: [][]string{{"の", "を", "から"}},
			Fn:   p.cmdGetWindow,
		},
	}
}

func windowHandle(v value.Value) (int, error) {
	number, ok := v.Number()
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > maxNativeWindowInt || number != math.Trunc(number) {
		return 0, fmt.Errorf("ウィンドウには0から%dまでの整数ハンドルを指定してください", maxNativeWindowInt)
	}
	return int(number), nil
}

func (p *Plugin) cmdChangeWindow(_ stdlib.Context, args []value.Value) (value.Value, error) {
	if p.windows == nil {
		return value.Undefined(), errors.New("『ウィンドウ変更』はgonako-guiのウィンドウ内でのみ使えます")
	}
	settings, err := ParseWindowSettings(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	handle, err := windowHandle(stdlib.Arg(args, 1))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.windows.Change(handle, settings)
}

func (p *Plugin) cmdGetWindow(_ stdlib.Context, args []value.Value) (value.Value, error) {
	if p.windows == nil {
		return value.Undefined(), errors.New("『ウィンドウ取得』はgonako-guiのウィンドウ内でのみ使えます")
	}
	handle, err := windowHandle(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	info, err := p.windows.Info(handle)
	if err != nil {
		return value.Undefined(), err
	}
	return windowInfoValue(info), nil
}

func (p *Plugin) cmdConfirm(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	if dialogs, ok := ctx.(stdlib.DialogContext); ok {
		_, accepted, supported, err := dialogs.ShowDialog("confirm", value.ToString(stdlib.Arg(args, 0)))
		if err != nil {
			return value.Undefined(), err
		}
		if supported {
			return value.Bool(accepted), nil
		}
	}
	return value.Bool(false), nil
}

// choiceDialogPayload はボタン選択・リスト選択のダイアログ要求をJSONへ載せて
// DialogContext.ShowDialog(kind, message)のmessageに渡すための入れ物。
// 既存のShowDialogは文字列2つしか運べないため、候補一覧はJSON化して詰める。
type choiceDialogPayload struct {
	Label string   `json:"label,omitempty"`
	Items []string `json:"items"`
}

// parseChoiceArgs は候補配列を解析する。要素0が「#」で始まっていれば、
// それをダイアログ上部に表示するラベルとして扱い、候補から取り除く。
func parseChoiceArgs(v value.Value) (label string, items []string) {
	items = valuesFromArray(v)
	if len(items) > 0 && strings.HasPrefix(items[0], "#") {
		label = strings.TrimSpace(strings.TrimPrefix(items[0], "#"))
		items = items[1:]
	}
	return label, items
}

func (p *Plugin) showChoiceDialog(ctx stdlib.Context, kind string, args []value.Value) (value.Value, error) {
	label, items := parseChoiceArgs(stdlib.Arg(args, 0))
	payload, err := json.Marshal(choiceDialogPayload{Label: label, Items: items})
	if err != nil {
		return value.String(""), err
	}
	dialogs, ok := ctx.(stdlib.DialogContext)
	if !ok {
		return value.String(""), nil
	}
	answer, accepted, supported, err := dialogs.ShowDialog(kind, string(payload))
	if err != nil {
		return value.String(""), err
	}
	if supported && accepted {
		return value.String(answer), nil
	}
	return value.String(""), nil
}

func (p *Plugin) cmdButtonChoice(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.showChoiceDialog(ctx, "buttons", args)
}

func (p *Plugin) cmdListChoice(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.showChoiceDialog(ctx, "list", args)
}

// customDialogPayload は「カスタムダイアログ表示」の要求をJSONへ載せて
// DialogContext.ShowDialog(kind, message)のmessageに渡すための入れ物。
type customDialogPayload struct {
	HTML  string   `json:"html"`
	Items []string `json:"items"`
}

func (p *Plugin) cmdCustomDialog(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	html := value.ToString(stdlib.Arg(args, 0))
	items := valuesFromArray(stdlib.Arg(args, 1))
	// json.Marshalは既定でHTMLの`<`>`&`をエスケープしてしまうため、
	// HTML文字列をそのままJavaScript側へ届けられるようEscapeHTMLを切る。
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(customDialogPayload{HTML: html, Items: items}); err != nil {
		return value.String(""), err
	}
	payload := bytes.TrimRight(buf.Bytes(), "\n")
	dialogs, ok := ctx.(stdlib.DialogContext)
	if !ok {
		return value.String(""), nil
	}
	answer, accepted, supported, err := dialogs.ShowDialog("custom", string(payload))
	if err != nil {
		return value.String(""), err
	}
	if supported && accepted {
		return value.String(answer), nil
	}
	return value.String(""), nil
}

func (p *Plugin) cmdDisplayHTML(_ stdlib.Context, args []value.Value) (value.Value, error) {
	p.screen.DisplayHTML(value.ToString(stdlib.Arg(args, 0)))
	return value.Undefined(), nil
}

// domParentVar は追加先の親要素を保持するシステム変数名。本家と同じく、
// この変数が唯一の正であり、Screen側には親要素の控えを持たない。
const domParentVar = "DOM親要素"

func (p *Plugin) cmdSetDOMParent(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.setDOMParent(ctx, args, "DOM親要素設定")
}

func (p *Plugin) cmdSetDOMParentAlias(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.setDOMParent(ctx, args, "DOM親部品設定")
}

func (p *Plugin) setDOMParent(ctx stdlib.Context, args []value.Value, command string) (value.Value, error) {
	handle, err := p.resolveDOMParent(stdlib.Arg(args, 0), command)
	if err != nil {
		return value.Null(), err
	}
	p.screen.setParent(handle)
	ctx.SetSysVar(domParentVar, value.Number(float64(handle)))
	return value.Number(float64(handle)), nil
}

// currentParent は部品の追加先ハンドルを返す。『DOM親要素』へ直接代入された
// 値も追随したいので、システム変数が使えるならそちらを正とし、使えないときだけ
// Screen側の控えを使う。
func (p *Plugin) currentParent(ctx stdlib.Context, command string) (int, error) {
	if !p.domParentVarUsable(ctx) {
		return p.screen.parent(), nil
	}
	target := ctx.SysVar(domParentVar)
	switch target.Kind() {
	case value.KindUndefined, value.KindNull:
		return 0, nil
	}
	handle, err := p.resolveDOMParent(target, command)
	if err != nil {
		return 0, err
	}
	p.screen.setParent(handle)
	return handle, nil
}

// domParentVarUsable は『DOM親要素』への代入がVMに届くかを一度だけ調べる。
// VMはプログラム中に名前が現れない変数に記憶領域を割り当てないため、
// SetSysVarが黙って捨てられることがある。書いて読み直すことでそれを見分ける。
// 調べたあとは元の値へ必ず戻す。
func (p *Plugin) domParentVarUsable(ctx stdlib.Context) bool {
	p.domParentMu.Lock()
	defer p.domParentMu.Unlock()
	if p.domParentProbed {
		return p.domParentUsable
	}
	p.domParentProbed = true
	saved := ctx.SysVar(domParentVar)
	const probe = -12345
	ctx.SetSysVar(domParentVar, value.Number(probe))
	if n, ok := ctx.SysVar(domParentVar).Number(); ok && n == probe {
		p.domParentUsable = true
	}
	ctx.SetSysVar(domParentVar, saved)
	return p.domParentUsable
}

func (p *Plugin) resolveDOMParent(target value.Value, command string) (int, error) {
	if selector, ok := target.String(); ok {
		if selector == "" {
			return 0, nil
		}
		if handle, found := p.screen.query(selector); found {
			return handle, nil
		}
		if handle, found := p.screen.queryByID(selector); found {
			return handle, nil
		}
		return 0, fmt.Errorf("『%s』で要素『%s』が見つかりません。", command, selector)
	}
	if number, ok := target.Number(); ok && number == 0 {
		return 0, nil
	}
	handle, err := handleValue(target)
	if err != nil {
		return 0, err
	}
	if !p.screen.hasNode(handle) {
		return 0, fmt.Errorf("『%s』で画面部品ハンドル『%d』が見つかりません。", command, handle)
	}
	return handle, nil
}

func validDOMTag(tag string) bool {
	if tag == "" {
		return false
	}
	for i, r := range tag {
		if i == 0 {
			if !unicode.IsLetter(r) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
			return false
		}
	}
	return true
}

func (p *Plugin) cmdSetDOMSkin(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	skin := value.ToString(stdlib.Arg(args, 0))
	usable := p.domSkinVarUsable(ctx)
	p.domSkinMu.Lock()
	p.domSkin = skin
	p.domSkinMu.Unlock()
	if usable {
		ctx.SetSysVar("DOMスキン", value.String(skin))
	}
	return value.Undefined(), nil
}

func (p *Plugin) currentDOMSkin(ctx stdlib.Context) string {
	if p.domSkinVarUsable(ctx) {
		skin, _ := ctx.SysVar("DOMスキン").String()
		return skin
	}
	p.domSkinMu.Lock()
	defer p.domSkinMu.Unlock()
	return p.domSkin
}

// domSkinVarUsable は『DOMスキン』への代入がVMに届くかを一度だけ調べる。
// DOMスキン設定だけを使うソースでは定数の初期値は読めても書き込み先がない。
func (p *Plugin) domSkinVarUsable(ctx stdlib.Context) bool {
	p.domSkinMu.Lock()
	defer p.domSkinMu.Unlock()
	if p.domSkinProbed {
		return p.domSkinUsable
	}
	p.domSkinProbed = true
	saved := ctx.SysVar("DOMスキン")
	probe := value.String("\x00gonako-dom-skin-probe")
	ctx.SetSysVar("DOMスキン", probe)
	if got, ok := ctx.SysVar("DOMスキン").String(); ok && got == "\x00gonako-dom-skin-probe" {
		p.domSkinUsable = true
	}
	ctx.SetSysVar("DOMスキン", saved)
	return p.domSkinUsable
}

// applyDOMSkin は本家と同じく、選択名に対応する関数がある場合だけ呼ぶ。
// コールバックには元のタグ名と、作成した部品の数値ハンドルを渡す。
func (p *Plugin) applyDOMSkin(ctx stdlib.Context, tag string, handle int) error {
	dict, ok := ctx.SysVar("DOMスキン辞書").Dict()
	if !ok || dict == nil {
		return nil
	}
	item, found := dict.Get(p.currentDOMSkin(ctx))
	if !found {
		return nil
	}
	fn, ok := item.Func()
	if !ok || fn == nil {
		return nil
	}
	_, err := ctx.CallFunc(fn, []value.Value{value.String(tag), value.Number(float64(handle))})
	return err
}

func (p *Plugin) autoBreakEnabled(ctx stdlib.Context) bool {
	options, ok := ctx.SysVar("DOM部品オプション").Dict()
	if !ok || options == nil {
		return false
	}
	enabled, found := options.Get("自動改行")
	return found && value.ToBool(enabled)
}

func (p *Plugin) createPartHandle(ctx stdlib.Context, command, tag, text, html, name string) (int, error) {
	parent, err := p.currentParent(ctx, command)
	if err != nil {
		return 0, err
	}
	h := p.screen.create(tag, text, html, name, parent)
	if err := p.finishPart(ctx, tag, h, parent); err != nil {
		return 0, err
	}
	return h, nil
}

func (p *Plugin) finishPart(ctx stdlib.Context, tag string, handle, parent int) error {
	if err := p.applyDOMSkin(ctx, tag, handle); err != nil {
		return err
	}
	// 自動改行はスキンを適用せず、作成した部品と同じ親へ追加する。
	// brにもハンドルを割り当て、Go側モデルとWebView側の要素を一致させる。
	if p.autoBreakEnabled(ctx) {
		p.screen.create("br", "", "", "", parent)
	}
	return nil
}

func (p *Plugin) createPart(ctx stdlib.Context, command, tag, text, html, name string) (value.Value, error) {
	h, err := p.createPartHandle(ctx, command, tag, text, html, name)
	if err != nil {
		return value.Undefined(), err
	}
	return value.Number(float64(h)), nil
}

func (p *Plugin) cmdCreateDOMPart(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	target := stdlib.Arg(args, 0)
	if _, isString := target.String(); !isString {
		handle, err := handleValue(target)
		if err != nil {
			return value.Undefined(), err
		}
		parent, err := p.currentParent(ctx, "DOM部品作成")
		if err != nil {
			return value.Undefined(), err
		}
		if err := p.screen.append(handle, parent, "DOM部品作成"); err != nil {
			return value.Undefined(), err
		}
		return value.Number(float64(handle)), nil
	}
	tag := strings.TrimSpace(value.ToString(target))
	if !validDOMTag(tag) {
		return value.Undefined(), fmt.Errorf("『DOM部品作成』のタグ名『%s』が不正です。", tag)
	}
	return p.createPart(ctx, "DOM部品作成", strings.ToLower(tag), "", "", "")
}

func (p *Plugin) cmdCreateDOMElement(_ stdlib.Context, args []value.Value) (value.Value, error) {
	tag := strings.TrimSpace(value.ToString(stdlib.Arg(args, 0)))
	if !validDOMTag(tag) {
		return value.Undefined(), fmt.Errorf("『DOM要素作成』のタグ名『%s』が不正です。", tag)
	}
	handle := p.screen.createDetached(strings.ToLower(tag))
	return value.Number(float64(handle)), nil
}

func (p *Plugin) cmdRemoveDOMPart(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	target := stdlib.Arg(args, 0)
	handle := 0
	if selector, ok := target.String(); ok {
		var found bool
		handle, found = p.screen.query(selector)
		if !found {
			handle, found = p.screen.queryByID(selector)
		}
		if !found {
			return value.Undefined(), fmt.Errorf("『DOM部品削除』で要素『%s』が見つかりません。", selector)
		}
	} else {
		var err error
		handle, err = handleValue(target)
		if err != nil {
			return value.Undefined(), err
		}
	}
	current, _ := p.currentParent(ctx, "DOM部品削除")
	removed, err := p.screen.remove(handle, "DOM部品削除")
	if err != nil {
		return value.Undefined(), err
	}
	if _, ok := removed[current]; ok {
		p.screen.setParent(0)
		ctx.SetSysVar(domParentVar, value.Number(0))
	}
	return value.Undefined(), nil
}

func (p *Plugin) cmdCreateLabel(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.createPart(ctx, "ラベル作成", "span", value.ToString(stdlib.Arg(args, 0)), "", "")
}

func (p *Plugin) cmdCreateEditor(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.createPart(ctx, "エディタ作成", "input", value.ToString(stdlib.Arg(args, 0)), "", "")
}

func (p *Plugin) cmdCreateTextArea(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.createPart(ctx, "テキストエリア作成", "textarea", value.ToString(stdlib.Arg(args, 0)), "", "")
}

func (p *Plugin) cmdCreateButton(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.createPart(ctx, "ボタン作成", "button", value.ToString(stdlib.Arg(args, 0)), "", "")
}

func (p *Plugin) cmdCreateSubmit(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.createPart(ctx, "送信ボタン作成", "submit", value.ToString(stdlib.Arg(args, 0)), "", "")
}

func (p *Plugin) cmdCreateForm(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	form, err := p.createPartHandle(ctx, "フォーム作成", "form", "", "", "")
	if err != nil {
		return value.Undefined(), err
	}
	if attrs, ok := stdlib.Arg(args, 0).Dict(); ok && attrs != nil {
		values, err := stringMap(stdlib.Arg(args, 0))
		if err == nil {
			_ = p.screen.setAttributes(form, values)
		}
	}
	for _, row := range formRows(stdlib.Arg(args, 1)) {
		p.screen.create("label", row[0], "", "", form)
		editor := p.screen.create("input", row[1], "", row[0], form)
		_ = p.screen.setAttributes(editor, map[string]string{"name": row[0]})
	}
	p.screen.create("submit", "送信", "", "", form)
	return value.Number(float64(form)), nil
}

func (p *Plugin) cmdCreateCanvas(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := p.createPartHandle(ctx, "キャンバス作成", "canvas", "", "", "")
	if err != nil {
		return value.Undefined(), err
	}
	width, height := value.Undefined(), value.Undefined()
	if size, ok := stdlib.Arg(args, 0).Array(); ok && size != nil {
		width, height = size.Get(0), size.Get(1)
	}
	dimensions := map[string]string{"width": value.ToString(width), "height": value.ToString(height)}
	if err := p.screen.setAttributes(h, dimensions); err != nil {
		return value.Undefined(), err
	}
	if err := p.screen.setStyles(h, dimensions); err != nil {
		return value.Undefined(), err
	}
	return value.Number(float64(h)), nil
}

func (p *Plugin) cmdCreateImage(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.createAttributedPart(ctx, "画像作成", "img", "", map[string]string{"src": value.ToString(stdlib.Arg(args, 0))})
}

func (p *Plugin) cmdCreateBreak(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
	return p.createPart(ctx, "改行作成", "br", "", "", "")
}

func (p *Plugin) cmdCreateCheckbox(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	parent, err := p.currentParent(ctx, "チェックボックス作成")
	if err != nil {
		return value.Undefined(), err
	}
	wrapper := p.screen.create("span", "", "", "", parent)
	inputID := fmt.Sprintf("nadesi-dom-%d", wrapper)
	input := p.screen.createWithAttributes("input", "on", "", "", wrapper, map[string]string{
		"type": "checkbox", "id": inputID,
	})
	p.screen.createWithAttributes("label", value.ToString(stdlib.Arg(args, 0)), "", "", wrapper, map[string]string{"for": inputID})
	if err := p.finishPart(ctx, "span", wrapper, parent); err != nil {
		return value.Undefined(), err
	}
	return value.Number(float64(input)), nil
}

func valuesFromArray(v value.Value) []string {
	array, ok := v.Array()
	if !ok || array == nil {
		return nil
	}
	items := make([]string, array.Len())
	for i := range items {
		items[i] = value.ToString(array.Get(i))
	}
	return items
}

func (p *Plugin) cmdCreateSelect(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	parent, err := p.currentParent(ctx, "セレクトボックス作成")
	if err != nil {
		return value.Undefined(), err
	}
	h := p.screen.create("select", "", "", "", parent)
	p.screen.appendOptions(h, valuesFromArray(stdlib.Arg(args, 0)))
	if err := p.finishPart(ctx, "select", h, parent); err != nil {
		return value.Undefined(), err
	}
	return value.Number(float64(h)), nil
}

func (p *Plugin) cmdSetSelectItems(_ stdlib.Context, args []value.Value) (value.Value, error) {
	target := stdlib.Arg(args, 1)
	var handle int
	if selector, ok := target.String(); ok {
		var found bool
		handle, found = p.screen.query(selector)
		if !found {
			return value.Undefined(), fmt.Errorf("『セレクトボックスアイテム設定』で要素『%s』が見つかりません。", selector)
		}
	} else {
		var err error
		handle, err = handleValue(target)
		if err != nil {
			return value.Undefined(), err
		}
	}
	return value.Undefined(), p.screen.replaceOptions(handle, valuesFromArray(stdlib.Arg(args, 0)))
}

func (p *Plugin) createAttributedPart(ctx stdlib.Context, command, tag, text string, attrs map[string]string) (value.Value, error) {
	h, err := p.createPartHandle(ctx, command, tag, text, "", "")
	if err != nil {
		return value.Undefined(), err
	}
	if len(attrs) > 0 {
		if err := p.screen.setAttributes(h, attrs); err != nil {
			return value.Undefined(), err
		}
	}
	return value.Number(float64(h)), nil
}

func (p *Plugin) cmdCreateColorInput(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
	return p.createAttributedPart(ctx, "色選択ボックス作成", "input", "#000000", map[string]string{"type": "color"})
}

func (p *Plugin) cmdCreateDateInput(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
	return p.createAttributedPart(ctx, "日付選択ボックス作成", "input", "", map[string]string{"type": "date"})
}

func (p *Plugin) cmdCreatePasswordInput(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.createAttributedPart(ctx, "パスワード入力エディタ作成", "input", value.ToString(stdlib.Arg(args, 0)), map[string]string{"type": "password"})
}

func (p *Plugin) cmdCreateRangeInput(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	minimum, maximum, initial := value.Number(0), value.Number(100), value.Number(50)
	if ranges, ok := stdlib.Arg(args, 0).Array(); ok && ranges != nil && ranges.Len() >= 2 {
		minimum, maximum = ranges.Get(0), ranges.Get(1)
		if ranges.Len() >= 3 {
			initial = ranges.Get(2)
		} else {
			initial = value.Number(math.Floor((value.ToNumber(maximum) - value.ToNumber(minimum)) / 2))
		}
	}
	return p.createAttributedPart(ctx, "値指定バー作成", "input", value.ToString(initial), map[string]string{
		"type": "range", "min": value.ToString(minimum), "max": value.ToString(maximum),
	})
}

func (p *Plugin) cmdSetText(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.setText(h, value.ToString(stdlib.Arg(args, 1)))
}

func (p *Plugin) cmdGetText(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.String(""), err
	}
	text, err := p.screen.text(h)
	return value.String(text), err
}

func (p *Plugin) cmdSetChecked(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.setChecked(h, value.ToBool(stdlib.Arg(args, 1)))
}

func (p *Plugin) cmdGetChecked(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.Bool(false), err
	}
	on, err := p.screen.isChecked(h)
	return value.Bool(on), err
}

func (p *Plugin) cmdSetStyles(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	styles, err := stringMap(stdlib.Arg(args, 1))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.setStyles(h, styles)
}

func (p *Plugin) cmdSetAttribute(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	attrs := map[string]string{value.ToString(stdlib.Arg(args, 1)): value.ToString(stdlib.Arg(args, 2))}
	return value.Undefined(), p.screen.setAttributes(h, attrs)
}

func (p *Plugin) cmdSetAttributes(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	attrs, err := stringMap(stdlib.Arg(args, 1))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.setAttributes(h, attrs)
}

func (p *Plugin) cmdGetElementByID(_ stdlib.Context, args []value.Value) (value.Value, error) {
	if handle, ok := p.screen.queryByID(value.ToString(stdlib.Arg(args, 0))); ok {
		return value.Number(float64(handle)), nil
	}
	return value.Null(), nil
}

func (p *Plugin) cmdGetElement(_ stdlib.Context, args []value.Value) (value.Value, error) {
	query := stdlib.Arg(args, 0)
	selector, isString := query.String()
	if !isString {
		// TypeScript版と同じく、DOMハンドルが渡された場合はそのまま返す。
		return query, nil
	}
	if handle, ok := p.screen.query(selector); ok {
		return value.Number(float64(handle)), nil
	}
	return value.Null(), nil
}

func (p *Plugin) cmdGetAllElements(_ stdlib.Context, args []value.Value) (value.Value, error) {
	handles := p.screen.queryAll(value.ToString(stdlib.Arg(args, 0)))
	values := make([]value.Value, len(handles))
	for i, handle := range handles {
		values[i] = value.Number(float64(handle))
	}
	return value.ArrayValue(value.NewArray(values...)), nil
}

func (p *Plugin) cmdSetHTML(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.setHTML(h, value.ToString(stdlib.Arg(args, 1)))
}

func (p *Plugin) cmdGetHTML(_ stdlib.Context, args []value.Value) (value.Value, error) {
	h, err := handleValue(stdlib.Arg(args, 0))
	if err != nil {
		return value.String(""), err
	}
	html, err := p.screen.html(h)
	return value.String(html), err
}

func (p *Plugin) cmdFocus(_ stdlib.Context, args []value.Value) (value.Value, error) {
	target := stdlib.Arg(args, 0)
	if selector, ok := target.String(); ok {
		h, found := p.screen.query(selector)
		if !found {
			return value.Undefined(), nil
		}
		return value.Undefined(), p.screen.focus(h)
	}
	if target.Kind() == value.KindNull || target.Kind() == value.KindUndefined {
		return value.Undefined(), nil
	}
	h, err := handleValue(target)
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.focus(h)
}

func (p *Plugin) bindEvent(ctx stdlib.Context, args []value.Value, event string) (value.Value, error) {
	fn, err := callable(ctx, stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	h, err := handleValue(stdlib.Arg(args, 1))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.bind(h, event, eventBinding{ctx: ctx, fn: fn})
}

func (p *Plugin) cmdOnClick(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "click")
}

func (p *Plugin) cmdOnKeyDown(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "keydown")
}

func (p *Plugin) cmdOnMouseDown(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "mousedown")
}

func (p *Plugin) cmdOnMouseUp(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "mouseup")
}

func (p *Plugin) cmdOnMouseMove(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "mousemove")
}

func (p *Plugin) cmdOnMouseEnter(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "mouseenter")
}

func (p *Plugin) cmdOnMouseLeave(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "mouseleave")
}

func (p *Plugin) cmdOnWheel(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "wheel")
}

func (p *Plugin) cmdOnDblClick(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "dblclick")
}

func (p *Plugin) cmdOnContextMenu(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "contextmenu")
}

func (p *Plugin) cmdOnChange(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "change")
}

func (p *Plugin) cmdOnSubmit(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	return p.bindEvent(ctx, args, "submit")
}

func (p *Plugin) cmdOnFileDrop(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	fn, err := callable(ctx, stdlib.Arg(args, 0))
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), p.screen.bind(0, "drop", eventBinding{ctx: ctx, fn: fn})
}

func (p *Plugin) cmdSelectFile(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	path, err := p.dialogs.open(
		normalizeDefaultDir(contextBaseDir(ctx)),
		normalizeExtensions(value.ToString(stdlib.Arg(args, 0))),
	)
	if err != nil {
		return value.String(""), err
	}
	return value.String(path), nil
}

func (p *Plugin) cmdSelectSaveFile(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	// 保存先の拡張子は単一が自然なので、「;」区切りで複数指定されたら
	// 先頭の有効な拡張子を既定の名前・補完に使う
	extension := normalizeExtension(value.ToString(stdlib.Arg(args, 0)))
	path, err := p.dialogs.save(normalizeDefaultDir(contextBaseDir(ctx)), defaultFileName(extension), extension)
	if err != nil {
		return value.String(""), err
	}
	return value.String(addDefaultExtension(path, extension)), nil
}

func (p *Plugin) cmdSelectFolder(_ stdlib.Context, args []value.Value) (value.Value, error) {
	path, err := p.dialogs.folder(normalizeDefaultDir(value.ToString(stdlib.Arg(args, 0))))
	if err != nil {
		return value.String(""), err
	}
	return value.String(path), nil
}

type windowConfig struct {
	title  string
	width  int
	height int
	debug  bool
}

// defaultWindowConfig は『ウィンドウ作成』の既定の設定を返す。
func defaultWindowConfig() windowConfig {
	return windowConfig{
		title:  "なでしこ3",
		width:  960,
		height: 640,
		debug:  false,
	}
}

// parseWindowConfig は辞書からウィンドウ設定を読む。
// 日本語キーがあればそれを、無ければ英語キーを使う。
func parseWindowConfig(v value.Value) windowConfig {
	cfg := defaultWindowConfig()

	d, ok := v.Dict()
	if !ok || d == nil {
		return cfg
	}

	// タイトル / title
	if tv, ok := getWindowSetting(d, "タイトル", "title"); ok {
		cfg.title = value.ToString(tv)
	}

	// サイズ / size: [幅, 高さ] (例: [800, 600])
	if sv, ok := getWindowSetting(d, "サイズ", "size"); ok {
		if arr, isArr := sv.Array(); isArr && arr != nil && arr.Len() >= 2 {
			if w, ok := arr.Get(0).Number(); ok && w > 0 {
				cfg.width = int(w)
			}
			if h, ok := arr.Get(1).Number(); ok && h > 0 {
				cfg.height = int(h)
			}
		}
	}

	// 幅 / width
	if wv, ok := getWindowSetting(d, "幅", "width"); ok {
		if w, ok := wv.Number(); ok && w > 0 {
			cfg.width = int(w)
		}
	}

	// 高さ / height
	if hv, ok := getWindowSetting(d, "高さ", "height"); ok {
		if h, ok := hv.Number(); ok && h > 0 {
			cfg.height = int(h)
		}
	}

	// デバッグ / debug
	if dv, ok := getWindowSetting(d, "デバッグ", "debug"); ok {
		cfg.debug = value.ToBool(dv)
	}

	return cfg
}

// windowChildEnv は『ウィンドウ作成』が別プロセスを起動するときに
// 子プロセスへ渡す印。子側では別プロセス起動をせず、自分のプロセスで
// 直接WebViewを開く。
const windowChildEnv = "GONAKO_WINDOW_CHILD"

// windowRelaunchTarget は『ウィンドウ作成』が別プロセス起動に使う
// 実行ファイルを返す。対象でなければ "" を返す。
//
// 実行ファイル名に "gonako" を含むバイナリだけを対象にするのは、
// -url などの起動引数を解釈できるのが gonako / gonako-gui だけだから。
// ただし「Go言語でビルド」(Issue #426) で作った単体アプリのように、
// 名前に "gonako" を含みながら起動引数を解釈しないバイナリが自分自身を
// 再起動すると、子がさらに子を生む無限ループになる。そのため、
// 起動された子プロセス (windowChildEnv が立つ) では再起動しない。
func windowRelaunchTarget(exe string, isChild bool) string {
	if isChild {
		return ""
	}
	base := filepath.Base(exe)
	if strings.Contains(base, "gonako-gui") {
		return exe
	}
	if !strings.Contains(base, "gonako") {
		return ""
	}
	// gonako (CUI) の場合は同じディレクトリにある gonako-gui を探す。
	// 見つからなければ gonako 自身を起動する (従来の挙動)。
	cand := filepath.Join(filepath.Dir(exe), "gonako-gui")
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return exe
}

// cmdCreateWindow opens a WebView window for the given URL or HTML string with options.
// (OPTION_OBJでURLの|OPTION_OBJでURLを) ウィンドウ作成
func (p *Plugin) cmdCreateWindow(_ stdlib.Context, args []value.Value) (value.Value, error) {
	if len(args) < 1 {
		return value.Undefined(), nil
	}

	var furl string
	cfg := defaultWindowConfig()

	if len(args) >= 2 {
		// args[0] = OPTION_OBJ, args[1] = URL
		optArg := stdlib.Arg(args, 0)
		urlArg := stdlib.Arg(args, 1)

		if optArg.Kind() == value.KindDict {
			cfg = parseWindowConfig(optArg)
			furl = value.ToString(urlArg)
		} else if urlArg.Kind() == value.KindDict {
			cfg = parseWindowConfig(urlArg)
			furl = value.ToString(optArg)
		} else {
			furl = value.ToString(urlArg)
		}
	} else {
		// 1引数の場合
		arg0 := stdlib.Arg(args, 0)
		if arg0.Kind() == value.KindDict {
			cfg = parseWindowConfig(arg0)
			d, _ := arg0.Dict()
			if uv, ok := d.Get("URL"); ok {
				furl = value.ToString(uv)
			} else if uv, ok := d.Get("url"); ok {
				furl = value.ToString(uv)
			} else if uv, ok := d.Get("HTML"); ok {
				furl = value.ToString(uv)
			} else if uv, ok := d.Get("html"); ok {
				furl = value.ToString(uv)
			}
		} else {
			furl = value.ToString(arg0)
		}
	}

	trimmed := strings.TrimSpace(furl)
	lower := strings.ToLower(trimmed)

	isHTML := strings.HasPrefix(lower, "<html") || strings.HasPrefix(lower, "<!doctype")

	var targetURL string
	if isHTML {
		// HTMLコンテンツの場合は一時HTMLファイルを作成して開く
		tmpFile, err := os.CreateTemp("", "nako_win_*.html")
		if err != nil {
			return value.Undefined(), fmt.Errorf("一時HTMLファイルの作成に失敗しました: %w", err)
		}
		defer tmpFile.Close()

		if _, err := tmpFile.WriteString(furl); err != nil {
			return value.Undefined(), fmt.Errorf("一時HTMLファイルへの書き込みに失敗しました: %w", err)
		}
		absPath, _ := filepath.Abs(tmpFile.Name())
		targetURL = "file://" + absPath
	} else if strings.HasPrefix(furl, "http://") || strings.HasPrefix(furl, "https://") || strings.HasPrefix(furl, "file://") {
		targetURL = furl
	} else {
		// 相対パスまたはローカルファイルパス
		absPath, err := filepath.Abs(furl)
		if err == nil {
			targetURL = "file://" + absPath
		} else {
			targetURL = furl
		}
	}

	// 実行中のバイナリ（gonako-gui または gonako）があるか確認し、別プロセスで起動
	// これによりGUIエディタ内からの呼び出しでもUIメインスレッドがブロックされない
	exe, err := os.Executable()
	if err == nil {
		if guiExe := windowRelaunchTarget(exe, os.Getenv(windowChildEnv) == "1"); guiExe != "" {
			cmdArgs := []string{
				"-url", targetURL,
				"-title", cfg.title,
				"-width", fmt.Sprintf("%d", cfg.width),
				"-height", fmt.Sprintf("%d", cfg.height),
			}
			if cfg.debug {
				cmdArgs = append(cmdArgs, "-debug")
			}
			cmd := exec.Command(guiExe, cmdArgs...)
			// 子プロセス側では再起動せず、直接WebViewを開かせる (下の
			// windowRelaunchTarget の説明を参照)。
			cmd.Env = append(os.Environ(), windowChildEnv+"=1")
			if err := cmd.Start(); err == nil {
				return value.Undefined(), nil
			}
		}
	}

	// フォールバック: 現在のプロセスで直接webviewを開く
	w := webview.New(cfg.debug)
	if w == nil {
		return value.Undefined(), fmt.Errorf("WebViewの作成に失敗しました")
	}
	defer w.Destroy()

	w.SetTitle(cfg.title)
	w.SetSize(cfg.width, cfg.height, webview.HintNone)
	if isHTML {
		w.SetHtml(furl)
	} else {
		w.Navigate(targetURL)
	}
	w.Run()

	return value.Undefined(), nil
}
