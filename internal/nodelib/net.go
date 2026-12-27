package nodelib

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// encodeDictAsFormData は辞書のキーを挿入順でURLエンコードして
// application/x-www-form-urlencoded 形式の文字列にする。
// url.Values.Encode() はキーをソートしてしまうため、挿入順を保つために手で組み立てる。
func encodeDictAsFormData(d *value.Dict) string {
	var pairs []string
	for _, k := range d.Keys() {
		if item, ok := d.Get(k); ok {
			pairs = append(pairs, url.QueryEscape(k)+"="+url.QueryEscape(value.ToString(item)))
		}
	}
	return strings.Join(pairs, "&")
}

// buildMultipartForm は辞書を multipart/form-data のボディに組み立てる。
// 戻り値は (ボディ, Content-Type)。辞書以外はエラーにする。
// POSTデータ生成の戻り値（URLエンコード済み文字列）を渡すミスが起きやすいため、案内を添える。
func buildMultipartForm(cmdName string, v value.Value) (*bytes.Buffer, string, error) {
	d, ok := v.Dict()
	if !ok {
		hint := ""
		if v.Kind() == value.KindString {
			hint = "。『POSTデータ生成』で作った文字列は渡せません。辞書型のデータをそのまま渡してください（文字列のボディを送るには『POST送信』を使います）"
		}
		return nil, "", fmt.Errorf("『%s』のパラメータには辞書型のデータを指定してください%s", cmdName, hint)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, k := range d.Keys() {
		item, ok := d.Get(k)
		if !ok {
			continue
		}
		if err := mw.WriteField(k, value.ToString(item)); err != nil {
			return nil, "", err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return &body, mw.FormDataContentType(), nil
}

// ajaxOptions は『AJAXオプション設定』で設定された辞書を検証した結果。
// 対応範囲は Issue #331 で次のとおり固定した（テストは ajax_options_test.go、
// 文書は docs/compat.md 第8節）。
//
//   - オプションを読む命令: 『AJAXテキスト取得』（『AJAX内容取得』『AJAX受信』は
//     同一実装の別名）、『AJAX_JSON取得』、『AJAXバイナリ取得』、
//     『AJAX送信時』（『AJAX受信時』『GET送信時』は同一実装）、
//     『AJAX保障送信』（『HTTP保障取得』『GET保障送信』は同一実装）。
//     本家 TypeScript 版が fetch(url, options) に AJAXオプションを渡す命令群と一致する。
//   - オプションを読まない命令: 『POST送信』『POSTフォーム送信』『POST送信時』
//     『POSTフォーム送信時』『POST保障送信』『POSTフォーム保障送信』と
//     DISCORD系。これらは本家でも自前の method・Content-Type・body を組み立てる
//     専用命令であり、AJAXオプションを波及させない。
//   - 対応項目は method（文字列）・headers（辞書）・body（文字列）だけ。
//     それ以外の項目は無言で捨てずエラーにする。
type ajaxOptions struct {
	method  string
	headers http.Header
	host    string
	hasHost bool
	body    string
	hasBody bool
}

// isHTTPTokenChar は RFC 9110 の token（メソッド名・ヘッダー名に使える文字）か。
func isHTTPTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return false
}

func isHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isHTTPTokenChar(s[i]) {
			return false
		}
	}
	return true
}

// validHeaderValue はヘッダー値に使える文字だけか（タブと表示可能な文字、
// および obs-text）。改行を含むとヘッダー注入になるため、事前に弾く。
func validHeaderValue(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\t' || (c >= 0x20 && c != 0x7f) {
			continue
		}
		return false
	}
	return true
}

// parseAjaxOptions は『AJAXオプション』の値を検証して ajaxOptions にする。
// 未設定・空文字列・空辞書は従来どおり GET・追加ヘッダーなし・body なしになる。
func parseAjaxOptions(v value.Value) (ajaxOptions, error) {
	opts := ajaxOptions{method: http.MethodGet, headers: make(http.Header)}
	switch v.Kind() {
	case value.KindUndefined:
		return opts, nil
	case value.KindString:
		if s, _ := v.String(); strings.TrimSpace(s) == "" {
			return opts, nil
		}
		return opts, fmt.Errorf("AJAXオプションには辞書を指定してください")
	}
	d, ok := v.Dict()
	if !ok {
		return opts, fmt.Errorf("AJAXオプションには辞書を指定してください")
	}
	seen := make(map[string]bool)
	for _, key := range d.Keys() {
		item, _ := d.Get(key)
		name := strings.ToLower(key)
		switch name {
		case "method", "headers", "body":
			if seen[name] {
				return opts, fmt.Errorf("AJAXオプションの項目『%s』が重複しています", key)
			}
			seen[name] = true
		default:
			return opts, fmt.Errorf("AJAXオプションの項目『%s』には対応していません。対応している項目はmethod・headers・bodyです", key)
		}
		switch name {
		case "method":
			if item.Kind() != value.KindString {
				return opts, fmt.Errorf("AJAXオプションのmethodには文字列を指定してください")
			}
			s, _ := item.String()
			method := strings.ToUpper(strings.TrimSpace(s))
			if !isHTTPToken(method) {
				return opts, fmt.Errorf("AJAXオプションのmethod『%s』が不正です", s)
			}
			opts.method = method
		case "body":
			if item.Kind() != value.KindString {
				return opts, fmt.Errorf("AJAXオプションのbodyには文字列を指定してください")
			}
			opts.body, _ = item.String()
			opts.hasBody = true
		case "headers":
			hd, ok := item.Dict()
			if !ok {
				return opts, fmt.Errorf("AJAXオプションのheadersには辞書を指定してください")
			}
			seenHeaders := make(map[string]bool)
			for _, hk := range hd.Keys() {
				hv, _ := hd.Get(hk)
				if seenHeaders[strings.ToLower(hk)] {
					return opts, fmt.Errorf("AJAXオプションのヘッダー『%s』が重複しています", hk)
				}
				seenHeaders[strings.ToLower(hk)] = true
				if !isHTTPToken(hk) {
					return opts, fmt.Errorf("AJAXオプションのヘッダー名『%s』が不正です", hk)
				}
				switch hv.Kind() {
				case value.KindString, value.KindNumber, value.KindBool:
				default:
					return opts, fmt.Errorf("AJAXオプションのヘッダー『%s』の値には文字列を指定してください", hk)
				}
				val := value.ToString(hv)
				if !validHeaderValue(val) {
					return opts, fmt.Errorf("AJAXオプションのヘッダー『%s』の値が不正です", hk)
				}
				// Go の http.Client が req.Header では無視するヘッダーの扱い。
				// 無言で捨てないため、Host は req.Host へ反映し、
				// Transport が管理する Content-Length / Transfer-Encoding はエラーにする。
				switch strings.ToLower(hk) {
				case "host":
					opts.host = val
					opts.hasHost = true
				case "content-length", "transfer-encoding":
					return opts, fmt.Errorf("AJAXオプションのヘッダー『%s』は指定できません", hk)
				default:
					opts.headers.Set(hk, val)
				}
			}
		}
	}
	// fetch と同じく、GET・HEAD のリクエストに body は付けられない。
	// 付けても Go の Transport が黙って捨てる場合があるため、ここで明示する。
	if opts.hasBody && (opts.method == http.MethodGet || opts.method == http.MethodHead) {
		return opts, fmt.Errorf("AJAXオプションのbodyはmethodがGET・HEADのとき指定できません")
	}
	return opts, nil
}

// newAjaxRequest は『AJAXオプション』を反映したリクエストを作る共通処理。
// AJAXオプション対応命令は client.Get ではなく、必ずこちらを使う。
func newAjaxRequest(optVal value.Value, reqURL string) (*http.Request, error) {
	opts, err := parseAjaxOptions(optVal)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if opts.hasBody {
		body = strings.NewReader(opts.body)
	}
	req, err := http.NewRequest(opts.method, reqURL, body)
	if err != nil {
		return nil, err
	}
	for k, vs := range opts.headers {
		req.Header[k] = append([]string(nil), vs...)
	}
	if opts.hasHost {
		req.Host = opts.host
	}
	return req, nil
}

// doAjax は AJAXオプション対応命令の共通送信処理。
func doAjax(client *http.Client, optVal value.Value, reqURL string) (*http.Response, error) {
	req, err := newAjaxRequest(optVal, reqURL)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

// 『AJAX失敗時』（AJAX:ONERROR）の保存と参照。
//
// VMはプログラム中に名前が現れない変数に記憶領域を割り当てないため、
// 『AJAX失敗時』の SetSysVar が黙って捨てられることがある（『AJAXオプション設定』
// と同じ事情。ajaxOptionValue のコメント参照）。その場合でもコールバックが
// 届くよう、設定命令は実行単位の CommandState にも控えを保存する。
//
// 読み出し側は、設定直後のシステム変数の値をスナップショットとして控えておき、
// 現在値がそれと食い違っていれば「設定後にプログラムが同じ名前へ直接代入・
// クリアした」と判断してシステム変数の最新値を優先する。システム変数に記憶領域が
// 無い場合、スナップショットも未定義のまま一致し続けるので控えが使われる。
const (
	// ajaxOnErrorCopyState は CommandState に置くコールバックの控え。
	ajaxOnErrorCopyState = "__ajaxOnErrorCopy"
	// ajaxOnErrorSnapshotState は設定直後のシステム変数の値。
	ajaxOnErrorSnapshotState = "__ajaxOnErrorSysVarSnapshot"
)

// sameAJAXCallback は『AJAX失敗時』の保存値として2つの値が同じかを判定する。
// 数値・文字列・真偽値・未定義は値で比べ、配列・辞書・関数は実体が
// 同じときだけ等しいとみなす（システム変数のスナップショット比較用）。
func sameAJAXCallback(a, b value.Value) bool {
	if a.Kind() != b.Kind() {
		return false
	}
	switch a.Kind() {
	case value.KindUndefined, value.KindNull:
		return true
	case value.KindBool:
		ab, _ := a.Bool()
		bb, _ := b.Bool()
		return ab == bb
	case value.KindNumber:
		an, _ := a.Number()
		bn, _ := b.Number()
		return an == bn
	case value.KindString:
		as, _ := a.String()
		bs, _ := b.String()
		return as == bs
	}
	// 配列・辞書・関数は実体（ポインタ）が同じなら同じ値。
	return a == b
}

// handleAJAXError は『AJAX失敗時』のコールバックを呼ぶ。
// 登録されていて呼び出せたときだけ handled=true を返し、呼び出し側は
// 従来どおりエラーを返すかどうかを決める。コールバック自身が返した
// エラーは callErr として返し、成功コールバックと同じく呼び出し元へ
// 伝搬させる。
func handleAJAXError(ctx stdlib.Context, err error) (result value.Value, handled bool, callErr error) {
	onErr := ctx.CommandState(ajaxOnErrorCopyState)
	if !sameAJAXCallback(ctx.SysVar("AJAX:ONERROR"), ctx.CommandState(ajaxOnErrorSnapshotState)) {
		// 設定後に直接代入・クリアされている。最新のシステム変数を優先する。
		onErr = ctx.SysVar("AJAX:ONERROR")
	}
	if onErr.Kind() == value.KindUndefined {
		return value.Undefined(), false, nil
	}
	fn, ok := toFunc(ctx, onErr)
	if !ok {
		return value.Undefined(), false, nil
	}
	msg := value.String(err.Error())
	// 引数を宣言しないコールバックでも『対象』からエラー内容を読めるようにする。
	ctx.SetSysVar("対象", msg)
	_, callErr = ctx.CallFunc(fn, []value.Value{msg})
	return value.Undefined(), true, callErr
}

// ajaxFailure はエラーを『AJAX失敗時』へ渡し、コールバックが無ければ
// これまでどおりエラーとして返す。コールバック内で起きたエラーは
// 握り潰さず、そのまま呼び出し元へ伝搬させる。
func ajaxFailure(ctx stdlib.Context, err error) (value.Value, error) {
	if v, handled, callErr := handleAJAXError(ctx, err); handled {
		if callErr != nil {
			return value.Undefined(), callErr
		}
		return v, nil
	}
	return value.Undefined(), err
}

func netCommands(m map[string]stdlib.Command) {
	client := &http.Client{Timeout: 30 * time.Second}
	// ダウンロード用。大きなファイルを扱うため全体のタイムアウトは設定せず、
	// 接続・TLS・応答ヘッダーの待ち時間だけを制限する。
	downloadClient := &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ForceAttemptHTTP2:     true,
	}}

	// ajaxOptionValue は現在の『AJAXオプション』の実効値を返す。
	//
	// VMはプログラム中に名前が現れない変数に記憶領域を割り当てないため、
	// 『AJAXオプション設定』の SetSysVar が黙って捨てられることがある
	// （guilib の『DOM親要素』と同じ事情）。その場合でも設定が届くよう、
	// 設定命令は実行単位の CommandState にも控えを保存する。状態を
	// netCommands のクロージャ変数に持つと、レジストリを使い回すホストで
	// 実行をまたいで残ってしまうため、控えも判定結果も CommandState に置く。
	// 読み出し側は、システム変数が使える場合（書いて読み直せる場合）に
	// だけそちらを正とし、プログラム中の直接代入を優先する。使えない場合は
	// 控えを使う（その場合は直接代入自体がプログラムに現れない）。
	ajaxOptionValue := func(ctx stdlib.Context) value.Value {
		usable := ctx.CommandState("__ajaxOptionUsable")
		if usable.Kind() == value.KindUndefined {
			saved := ctx.SysVar("AJAXオプション")
			const probe = "__AJAXオプション確認用__"
			ctx.SetSysVar("AJAXオプション", value.String(probe))
			ok := false
			if s, isStr := ctx.SysVar("AJAXオプション").String(); isStr && s == probe {
				ok = true
			}
			ctx.SetSysVar("AJAXオプション", saved)
			ctx.SetCommandState("__ajaxOptionUsable", value.Bool(ok))
			usable = value.Bool(ok)
		}
		if b, _ := usable.Bool(); b {
			return ctx.SysVar("AJAXオプション")
		}
		if savedCopy := ctx.CommandState("__ajaxOptionCopy"); savedCopy.Kind() != value.KindUndefined {
			return savedCopy
		}
		return ctx.SysVar("AJAXオプション")
	}

	m["ファイルダウンロード"] = stdlib.Command{Josi: [][]string{{"を", "から"}, {"に", "へ"}}, // @指定URLの内容をファイルへ直接ダウンロードして保存し、保存したバイト数を返す // @ふぁいるだうんろーど
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			n, err := downloadFile(ctx, downloadClient, ajaxOptionValue(ctx), str(a, 0), str(a, 1))
			if err != nil {
				return value.Undefined(), err
			}
			return value.Number(float64(n)), nil
		}}

	m["自分IPアドレス取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return value.String("127.0.0.1"), nil
		}
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				if ipnet.IP.To4() != nil {
					return value.String(ipnet.IP.String()), nil
				}
			}
		}
		return value.String("127.0.0.1"), nil
	}}

	m["自分IPV6アドレス取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return value.String("::1"), nil
		}
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				if ipnet.IP.To4() == nil && ipnet.IP.To16() != nil {
					return value.String(ipnet.IP.String()), nil
				}
			}
		}
		return value.String("::1"), nil
	}}

	m["POSTデータ生成"] = stdlib.Command{
		Josi: [][]string{{"の", "を"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			v := stdlib.Arg(a, 0)
			if d, ok := v.Dict(); ok {
				return value.String(encodeDictAsFormData(d)), nil
			}
			return value.String(value.ToString(v)), nil
		},
	}

	m["AJAXテキスト取得"] = stdlib.Command{
		Josi: [][]string{{"から", "の", "を"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			reqURL := str(a, 0)
			resp, err := doAjax(client, ajaxOptionValue(ctx), reqURL)
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(string(data)), nil
		},
	}
	m["AJAX内容取得"] = m["AJAXテキスト取得"]
	m["AJAX受信"] = m["AJAXテキスト取得"]

	m["AJAX_JSON取得"] = stdlib.Command{
		Josi: [][]string{{"から", "の", "を"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			reqURL := str(a, 0)
			resp, err := doAjax(client, ajaxOptionValue(ctx), reqURL)
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return value.Undefined(), err
			}
			return parseJSONBytes(data)
		},
	}

	m["AJAXバイナリ取得"] = stdlib.Command{
		Josi: [][]string{{"から", "の", "を"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			reqURL := str(a, 0)
			resp, err := doAjax(client, ajaxOptionValue(ctx), reqURL)
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return value.Undefined(), err
			}
			items := make([]value.Value, len(data))
			for i, b := range data {
				items[i] = value.Number(float64(b))
			}
			return value.ArrayValue(value.NewArray(items...)), nil
		},
	}

	m["POST送信"] = stdlib.Command{
		Josi: [][]string{{"まで", "へ", "に"}, {"を", "の"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			reqURL := str(a, 0)
			var bodyStr string
			v := stdlib.Arg(a, 1)
			if d, ok := v.Dict(); ok {
				bodyStr = encodeDictAsFormData(d)
			} else {
				bodyStr = value.ToString(v)
			}
			resp, err := client.Post(reqURL, "application/x-www-form-urlencoded", strings.NewReader(bodyStr))
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(string(data)), nil
		},
	}

	m["POSTフォーム送信"] = stdlib.Command{
		Josi: [][]string{{"まで", "へ", "に"}, {"を", "の"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			reqURL := str(a, 0)
			v := stdlib.Arg(a, 1)
			body, contentType, err := buildMultipartForm("POSTフォーム送信", v)
			if err != nil {
				return value.Undefined(), err
			}
			resp, err := client.Post(reqURL, contentType, body)
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(string(data)), nil
		},
	}

	m["AJAXオプション設定"] = stdlib.Command{
		Josi:       [][]string{{"に", "へ", "と"}},
		ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			v := stdlib.Arg(a, 0)
			ctx.SetSysVar("AJAXオプション", v)
			// システム変数に記憶領域が無い場合に備えた控え（ajaxOptionValue のコメント参照）。
			ctx.SetCommandState("__ajaxOptionCopy", v)
			return value.Undefined(), nil
		},
	}

	m["AJAX失敗時"] = stdlib.Command{
		Josi:       [][]string{{"の"}},
		ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			cb := stdlib.Arg(a, 0)
			// 大域変数として宣言しているプログラムとの互換のためシステム変数にも書く。
			ctx.SetSysVar("AJAX:ONERROR", cb)
			// システム変数に記憶領域が無い場合に備えた控えと、設定直後の値の
			// スナップショット（handleAJAXError のコメント参照）。
			ctx.SetCommandState(ajaxOnErrorCopyState, cb)
			ctx.SetCommandState(ajaxOnErrorSnapshotState, ctx.SysVar("AJAX:ONERROR"))
			return value.Undefined(), nil
		},
	}

	ajaxSendFn := func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
		callbackVal := stdlib.Arg(a, 0)
		reqURL := str(a, 1)
		resp, err := doAjax(client, ajaxOptionValue(ctx), reqURL)
		if err != nil {
			return ajaxFailure(ctx, err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return ajaxFailure(ctx, err)
		}
		textVal := value.String(string(data))
		ctx.SetSysVar("対象", textVal)
		if fn, ok := toFunc(ctx, callbackVal); ok {
			return ctx.CallFunc(fn, []value.Value{textVal})
		}
		return value.Undefined(), nil
	}
	m["AJAX送信時"] = stdlib.Command{Josi: [][]string{{"の", "で"}, {"まで", "へ", "に"}}, ReturnNone: true, Fn: ajaxSendFn}
	m["AJAX受信時"] = stdlib.Command{Josi: [][]string{{"で", "の"}, {"から", "を", "まで", "へ", "に"}}, ReturnNone: true, Fn: ajaxSendFn}
	m["GET送信時"] = stdlib.Command{Josi: [][]string{{"の", "で"}, {"まで", "へ", "に", "から", "を"}}, ReturnNone: true, Fn: ajaxSendFn}

	m["POST送信時"] = stdlib.Command{
		Josi:       [][]string{{"の", "で"}, {"まで", "へ", "に"}, {"を", "の", "で"}},
		ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			callbackVal := stdlib.Arg(a, 0)
			reqURL := str(a, 1)
			var bodyStr string
			v := stdlib.Arg(a, 2)
			if d, ok := v.Dict(); ok {
				bodyStr = encodeDictAsFormData(d)
			} else {
				bodyStr = value.ToString(v)
			}
			resp, err := client.Post(reqURL, "application/x-www-form-urlencoded", strings.NewReader(bodyStr))
			if err != nil {
				return ajaxFailure(ctx, err)
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return ajaxFailure(ctx, err)
			}
			textVal := value.String(string(data))
			ctx.SetSysVar("対象", textVal)
			if fn, ok := toFunc(ctx, callbackVal); ok {
				return ctx.CallFunc(fn, []value.Value{textVal})
			}
			return value.Undefined(), nil
		},
	}

	m["POSTフォーム送信時"] = stdlib.Command{
		Josi:       [][]string{{"の", "で"}, {"まで", "へ", "に"}, {"を", "の", "で"}},
		ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			callbackVal := stdlib.Arg(a, 0)
			reqURL := str(a, 1)
			v := stdlib.Arg(a, 2)
			body, contentType, err := buildMultipartForm("POSTフォーム送信時", v)
			// 引数不正など、送信前の組み立て失敗も失敗コールバックに渡す。
			if err != nil {
				return ajaxFailure(ctx, err)
			}
			resp, err := client.Post(reqURL, contentType, body)
			if err != nil {
				return ajaxFailure(ctx, err)
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return ajaxFailure(ctx, err)
			}
			textVal := value.String(string(data))
			ctx.SetSysVar("対象", textVal)
			if fn, ok := toFunc(ctx, callbackVal); ok {
				return ctx.CallFunc(fn, []value.Value{textVal})
			}
			return value.Undefined(), nil
		},
	}

	m["AJAX保障送信"] = stdlib.Command{
		Josi: [][]string{{"まで", "へ", "に", "の", "から", "を"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			reqURL := str(a, 0)
			resp, err := doAjax(client, ajaxOptionValue(ctx), reqURL)
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(string(data)), nil
		},
	}
	m["HTTP保障取得"] = stdlib.Command{
		Josi: [][]string{{"の", "から", "を", "まで", "へ", "に"}},
		Fn:   m["AJAX保障送信"].Fn,
	}
	m["GET保障送信"] = m["AJAX保障送信"]

	m["POST保障送信"] = stdlib.Command{
		Josi: [][]string{{"まで", "へ", "に", "の", "から", "を"}, {"を", "の", "で"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			return m["POST送信"].Fn(ctx, a)
		},
	}

	m["POSTフォーム保障送信"] = stdlib.Command{
		Josi: [][]string{{"まで", "へ", "に", "の", "から", "を"}, {"を", "の", "で"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			reqURL := str(a, 0)
			v := stdlib.Arg(a, 1)
			body, contentType, err := buildMultipartForm("POSTフォーム保障送信", v)
			if err != nil {
				return value.Undefined(), err
			}
			resp, err := client.Post(reqURL, contentType, body)
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(string(data)), nil
		},
	}

	m["DISCORD送信"] = stdlib.Command{
		Josi: [][]string{{"へ", "に"}, {"を", "の"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			webhookURL := str(a, 0)
			msg := str(a, 1)
			payload := map[string]string{"content": msg}
			data, err := json.Marshal(payload)
			if err != nil {
				return value.Undefined(), err
			}
			resp, err := client.Post(webhookURL, "application/json", bytes.NewReader(data))
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			if resp.StatusCode >= 400 {
				return value.Undefined(), fmt.Errorf("Discordへの送信に失敗しました (HTTP %d)", resp.StatusCode)
			}
			return value.Bool(true), nil
		},
	}

	m["DISCORDファイル送信"] = stdlib.Command{
		Josi:       [][]string{{"へ", "に"}, {"と"}, {"を"}},
		ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			webhookURL := str(a, 0)
			filePath := str(a, 1)
			msg := str(a, 2)

			var fileData []byte
			var ok bool
			if fileData, ok = ctx.ReadResource(filePath); !ok {
				var err error
				fileData, err = os.ReadFile(filePath)
				if err != nil {
					return value.Undefined(), fileError("読み込め", filePath, err)
				}
			}

			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			if err := mw.WriteField("content", msg); err != nil {
				return value.Undefined(), err
			}
			part, err := mw.CreateFormFile("file", filepath.Base(filePath))
			if err != nil {
				return value.Undefined(), err
			}
			if _, err := part.Write(fileData); err != nil {
				return value.Undefined(), err
			}
			if err := mw.Close(); err != nil {
				return value.Undefined(), err
			}

			resp, err := client.Post(webhookURL, mw.FormDataContentType(), &body)
			if err != nil {
				return value.Undefined(), err
			}
			defer resp.Body.Close()
			if resp.StatusCode >= 400 {
				return value.Undefined(), fmt.Errorf("『DISCORDファイル送信』に失敗しました (HTTP %d)", resp.StatusCode)
			}
			return value.Undefined(), nil
		},
	}
}

// parseJSONBytes はJSONバイト列をパースしてなでしこの値に変換する。
// 『JSONデコード』（stdlib.decodeJSON）と同じ規則・文面で、
// 解析失敗はすべて「JSONデコードに失敗しました。」を返す。
func parseJSONBytes(data []byte) (value.Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return value.Undefined(), errors.New("JSONデコードに失敗しました。")
	}
	v, err := parseJSONValue(dec, tok)
	if err != nil {
		return value.Undefined(), errors.New("JSONデコードに失敗しました。")
	}
	// 先頭の値の後に空白以外が残っていればエラーにする。
	// JSON.parse が末尾のゴミを許さないのと同じ規則。
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return value.Undefined(), errors.New("JSONデコードに失敗しました。")
	}
	return v, nil
}

func parseJSONValue(dec *json.Decoder, tok json.Token) (value.Value, error) {
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '[':
			var items []value.Value
			for dec.More() {
				next, err := dec.Token()
				if err != nil {
					return value.Undefined(), err
				}
				item, err := parseJSONValue(dec, next)
				if err != nil {
					return value.Undefined(), err
				}
				items = append(items, item)
			}
			if _, err := dec.Token(); err != nil {
				return value.Undefined(), err
			}
			return value.ArrayValue(value.NewArray(items...)), nil
		case '{':
			d := value.NewDict()
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return value.Undefined(), err
				}
				key, ok := keyTok.(string)
				if !ok {
					return value.Undefined(), fmt.Errorf("invalid json key: %v", keyTok)
				}
				valTok, err := dec.Token()
				if err != nil {
					return value.Undefined(), err
				}
				val, err := parseJSONValue(dec, valTok)
				if err != nil {
					return value.Undefined(), err
				}
				d.Set(key, val)
			}
			if _, err := dec.Token(); err != nil {
				return value.Undefined(), err
			}
			return value.DictValue(d), nil
		}
	case string:
		return value.String(t), nil
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		if err != nil {
			return value.Undefined(), err
		}
		return value.Number(f), nil
	case bool:
		return value.Bool(t), nil
	case nil:
		return value.Null(), nil
	}
	return value.Undefined(), nil
}

// downloadProgressStep は進捗コールバックを呼ぶ受信バイト数の間隔。
const downloadProgressStep = 256 * 1024

// downloadHeaders は『AJAXオプション』から headers 項目だけを取り出して検証する。
// method・body など他の項目は本命令では使わないため、あってもエラーにしない。
func downloadHeaders(optVal value.Value) (http.Header, string, bool, error) {
	headers := make(http.Header)
	switch optVal.Kind() {
	case value.KindUndefined:
		return headers, "", false, nil
	case value.KindString:
		if s, _ := optVal.String(); strings.TrimSpace(s) == "" {
			return headers, "", false, nil
		}
		return nil, "", false, fmt.Errorf("AJAXオプションには辞書を指定してください")
	}
	d, ok := optVal.Dict()
	if !ok {
		return nil, "", false, fmt.Errorf("AJAXオプションには辞書を指定してください")
	}
	var hd *value.Dict
	for _, key := range d.Keys() {
		if strings.ToLower(key) != "headers" {
			continue
		}
		if hd != nil {
			return nil, "", false, fmt.Errorf("AJAXオプションの項目『%s』が重複しています", key)
		}
		item, _ := d.Get(key)
		hd, ok = item.Dict()
		if !ok {
			return nil, "", false, fmt.Errorf("AJAXオプションのheadersには辞書を指定してください")
		}
	}
	if hd == nil {
		return headers, "", false, nil
	}
	host, hasHost := "", false
	seen := make(map[string]bool)
	for _, hk := range hd.Keys() {
		hv, _ := hd.Get(hk)
		lower := strings.ToLower(hk)
		if seen[lower] {
			return nil, "", false, fmt.Errorf("AJAXオプションのヘッダー『%s』が重複しています", hk)
		}
		seen[lower] = true
		if !isHTTPToken(hk) {
			return nil, "", false, fmt.Errorf("AJAXオプションのヘッダー名『%s』が不正です", hk)
		}
		switch hv.Kind() {
		case value.KindString, value.KindNumber, value.KindBool:
		default:
			return nil, "", false, fmt.Errorf("AJAXオプションのヘッダー『%s』の値には文字列を指定してください", hk)
		}
		val := value.ToString(hv)
		if !validHeaderValue(val) {
			return nil, "", false, fmt.Errorf("AJAXオプションのヘッダー『%s』の値が不正です", hk)
		}
		switch lower {
		case "host":
			host, hasHost = val, true
		case "content-length", "transfer-encoding":
			return nil, "", false, fmt.Errorf("AJAXオプションのヘッダー『%s』は指定できません", hk)
		default:
			headers.Set(hk, val)
		}
	}
	return headers, host, hasHost, nil
}

// downloadReader は受信バイト数の集計・進捗通知・強制停止の確認を行う Reader。
type downloadReader struct {
	r        io.Reader
	ctx      stdlib.Context
	cbFn     *value.Func
	hasCb    bool
	total    int64
	done     int64
	reported int64
	// reportedOnce は一度でも進捗を通知したかどうか。
	reportedOnce bool
}

func (d *downloadReader) Read(p []byte) (int, error) {
	if value.ToBool(d.ctx.CommandState("__fileProcessStop")) {
		return 0, errors.New("ファイルダウンロードを強制停止しました")
	}
	n, err := d.r.Read(p)
	d.done += int64(n)
	if d.hasCb && d.done-d.reported >= downloadProgressStep {
		d.report()
	}
	return n, err
}

// report は現在の進捗を『対象』へ設定してコールバックを呼ぶ。
// コールバックの戻り値のエラーは reportProgress と同じく無視する。
func (d *downloadReader) report() {
	d.reported = d.done
	d.reportedOnce = true
	reportProgress(d.ctx, d.cbFn, int(d.total), int(d.done))
}

// downloadFile は rawURL の内容を dest へストリーミングで保存し、保存したバイト数を返す。
// HTTP ステータスが 2xx でない場合は何も保存せずエラーにする。
func downloadFile(ctx stdlib.Context, client *http.Client, optVal value.Value, rawURL, dest string) (int64, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, fmt.Errorf("ダウンロードできるのはhttp/httpsのURLだけです")
	}
	headers, host, hasHost, err := downloadHeaders(optVal)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	for k, vs := range headers {
		req.Header[k] = append([]string(nil), vs...)
	}
	if hasHost {
		req.Host = host
	}
	// 共有クライアントは書き換えず、複製へリクエスト固有の CheckRedirect を差し込む。
	rc := *client
	rc.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("リダイレクトが10回を超えました")
		}
		// 別ホストへの転送では独自ヘッダーを渡さない。
		if r.URL.Host != via[0].URL.Host {
			for k := range headers {
				r.Header.Del(k)
			}
		}
		return nil
	}
	resp, err := rc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, fmt.Errorf("ダウンロードに失敗しました (HTTP %d)", resp.StatusCode)
	}

	cbFn, hasCb := toFunc(ctx, ctx.CommandState("__fileProcessCallback"))
	ctx.SetCommandState("__fileProcessStop", value.Bool(false))
	errStop := errors.New("ファイルダウンロードを強制停止しました")
	dr := &downloadReader{r: resp.Body, ctx: ctx, cbFn: cbFn, hasCb: hasCb, total: resp.ContentLength}
	err = writeFileAtomicFunc(dest, 0o644, func(w io.Writer) error {
		if _, err := io.Copy(w, dr); err != nil {
			return err
		}
		if value.ToBool(ctx.CommandState("__fileProcessStop")) {
			return errStop
		}
		// 直前の通知と同じ値なら完了通知を重ねない（0バイトでも1回は通知する）。
		if hasCb && (!dr.reportedOnce || dr.reported != dr.done) {
			dr.report()
			// 完了通知の中で強制停止された場合は保存を確定しない。
			if value.ToBool(ctx.CommandState("__fileProcessStop")) {
				return errStop
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("ダウンロードに失敗しました: %w", err)
	}
	return dr.done, nil
}
