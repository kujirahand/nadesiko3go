// Package maillib implements SMTP mail sending commands.
//
// 『メール設定』でSMTPサーバーを設定し、『メール送信』で1通送る。標準ライブラリ
// （net/smtp, net/mail, mime）だけで組み立てる。パスワードはログ・エラー文面・
// 戻り値のどこにも出さない。
package maillib

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

const (
	// EnvPassword は設定にパスワードが無いときに送信時に参照する環境変数名。
	EnvPassword = "NAKO_MAIL_PASSWORD"

	encSSL      = "ssl"
	encStartTLS = "starttls"
	encNone     = "なし"

	defaultPort    = 587
	sslPort        = 465
	dialTimeout    = 30 * time.Second
	sessionTimeout = 2 * time.Minute

	errNotConfigured = "メール送信: 最初に『メール設定』でSMTPサーバーを設定してください。"
)

// config は『メール設定』で保持するSMTP接続の設定。
type config struct {
	host       string
	port       int
	user       string
	password   string
	from       string
	encryption string
}

// Plugin owns the SMTP settings for one runtime.
type Plugin struct {
	cfg        config
	configured bool
}

func New() *Plugin { return &Plugin{} }

func (p *Plugin) FuncList() lexer.FuncList {
	list := lexer.FuncList{}
	stdlib.AddCommands(list, p.commands(), false)
	return list
}

func (p *Plugin) Impls() map[string]stdlib.Impl {
	return stdlib.CommandImpls(p.commands())
}

func (p *Plugin) commands() map[string]stdlib.Command {
	return map[string]stdlib.Command{
		"メール設定": { // @SMTPサーバーの接続情報（ホスト・ポート・ユーザー・パスワード・差出人・暗号化）を辞書で設定する // @めーるせってい
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.setup,
		},
		"メール送信": { // @辞書で指定した宛先・件名・本文・添付ファイルのメールをSMTPで送信する // @めーるそうしん
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.send,
		},
	}
}

// setup は『メール設定』。コピーへ検証しながら反映し、成功したときだけ差し替える
// （検証エラー時は実際の設定を書き換えない）。
func (p *Plugin) setup(_ stdlib.Context, args []value.Value) (value.Value, error) {
	dict, ok := stdlib.Arg(args, 0).Dict()
	if !ok || dict == nil {
		return value.Undefined(), errors.New("メール設定: 設定は辞書で指定してください。")
	}
	var next config
	next.host = strings.TrimSpace(dictString(dict, "ホスト"))
	if next.host == "" {
		return value.Undefined(), errors.New("メール設定: 『ホスト』を指定してください。")
	}
	if strings.ContainsAny(next.host, "\r\n") {
		return value.Undefined(), errors.New("メール設定: 『ホスト』に改行は指定できません。")
	}
	next.port = defaultPort
	if v, ok := dictValue(dict, "ポート"); ok {
		port, err := parsePort(v)
		if err != nil {
			return value.Undefined(), err
		}
		next.port = port
	}
	next.user = dictString(dict, "ユーザー")
	next.password = dictString(dict, "パスワード")
	next.from = strings.TrimSpace(dictString(dict, "差出人"))
	if hasCRLF(next.user) || hasCRLF(next.from) {
		return value.Undefined(), errors.New("メール設定: 『ユーザー』『差出人』に改行は指定できません。")
	}
	if next.port == sslPort {
		next.encryption = encSSL
	} else {
		next.encryption = encStartTLS
	}
	if v, ok := dictValue(dict, "暗号化"); ok {
		enc := strings.ToLower(strings.TrimSpace(value.ToString(v)))
		switch enc {
		case encSSL, encStartTLS, encNone:
			next.encryption = enc
		default:
			return value.Undefined(), fmt.Errorf("メール設定: 『暗号化』は \"starttls\"・\"ssl\"・\"なし\" のどれかで指定してください（指定値: %s）。", value.ToString(v))
		}
	}
	p.cfg = next
	p.configured = true
	return value.Undefined(), nil
}

func parsePort(v value.Value) (int, error) {
	var n float64
	if s, ok := v.String(); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return 0, fmt.Errorf("メール設定: 『ポート』は数値で指定してください（指定値: %s）。", s)
		}
		n = f
	} else if f, ok := v.Number(); ok {
		n = f
	} else {
		return 0, errors.New("メール設定: 『ポート』は数値で指定してください。")
	}
	if n != float64(int(n)) || n < 1 || n > 65535 {
		return 0, fmt.Errorf("メール設定: 『ポート』は1〜65535の整数で指定してください（指定値: %v）。", n)
	}
	return int(n), nil
}

// message は送信1通分の検証済みデータ。
type message struct {
	from       *mail.Address
	to, cc     []*mail.Address
	envelope   []string // 宛先+CC+BCC のアドレス部分（BCCはヘッダーに書かない）
	subject    string
	body       string
	attachment []attachment
}

type attachment struct {
	name string
	data []byte
}

func (p *Plugin) send(_ stdlib.Context, args []value.Value) (value.Value, error) {
	if !p.configured || p.cfg.host == "" {
		return value.Undefined(), errors.New(errNotConfigured)
	}
	dict, ok := stdlib.Arg(args, 0).Dict()
	if !ok || dict == nil {
		return value.Undefined(), errors.New("メール送信: メールの内容は辞書で指定してください。")
	}
	// 接続前にすべて検証する（添付ファイルの読み込み含む）
	msg, err := parseMessage(dict, p.cfg)
	if err != nil {
		return value.Undefined(), err
	}
	raw, err := buildMessage(msg, time.Now())
	if err != nil {
		return value.Undefined(), err
	}
	password := p.cfg.password
	if password == "" {
		password = os.Getenv(EnvPassword)
	}
	if p.cfg.user != "" && password == "" {
		return value.Undefined(), fmt.Errorf("メール送信: パスワードがありません。『メール設定』の『パスワード』か環境変数 %s で指定してください。", EnvPassword)
	}
	if err := deliver(p.cfg, password, msg, raw); err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), nil
}

func parseMessage(dict *value.Dict, cfg config) (*message, error) {
	m := &message{}
	var err error

	toList, err := addressList(dict, "宛先")
	if err != nil {
		return nil, err
	}
	if len(toList) == 0 {
		return nil, errors.New("メール送信: 『宛先』を指定してください。")
	}
	ccList, err := addressList(dict, "CC")
	if err != nil {
		return nil, err
	}
	bccList, err := addressList(dict, "BCC")
	if err != nil {
		return nil, err
	}
	m.to, m.cc = toList, ccList
	for _, group := range [][]*mail.Address{toList, ccList, bccList} {
		for _, a := range group {
			m.envelope = append(m.envelope, a.Address)
		}
	}

	fromText := strings.TrimSpace(dictString(dict, "差出人"))
	if fromText == "" {
		fromText = cfg.from
	}
	if fromText == "" {
		fromText = cfg.user
	}
	if fromText == "" {
		return nil, errors.New("メール送信: 『差出人』を指定してください（『メール設定』の差出人でも可）。")
	}
	from, err := parseAddresses("差出人", fromText)
	if err != nil {
		return nil, err
	}
	if len(from) != 1 {
		return nil, errors.New("メール送信: 『差出人』は1つだけ指定してください。")
	}
	m.from = from[0]

	m.subject = dictString(dict, "件名")
	if hasCRLF(m.subject) {
		return nil, errors.New("メール送信: 『件名』に改行は指定できません。")
	}
	m.body = dictString(dict, "本文")

	paths, err := stringList(dict, "添付")
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("メール送信: 添付ファイル『%s』が見つかりません。", path)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("メール送信: 添付『%s』はファイルではありません。", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("メール送信: 添付ファイル『%s』を読み込めません。", path)
		}
		m.attachment = append(m.attachment, attachment{name: filepath.Base(path), data: data})
	}
	return m, nil
}

// addressList は辞書のキーから文字列または配列のアドレスを集めて検証する。
func addressList(dict *value.Dict, key string) ([]*mail.Address, error) {
	items, err := stringList(dict, key)
	if err != nil {
		return nil, err
	}
	var out []*mail.Address
	for _, item := range items {
		addrs, err := parseAddresses(key, item)
		if err != nil {
			return nil, err
		}
		out = append(out, addrs...)
	}
	return out, nil
}

// parseAddresses はヘッダーインジェクションを拒否してからアドレスを解析する。
func parseAddresses(label, text string) ([]*mail.Address, error) {
	if hasCRLF(text) {
		return nil, fmt.Errorf("メール送信: 『%s』に改行は指定できません。", label)
	}
	addrs, err := mail.ParseAddressList(text)
	if err != nil {
		return nil, fmt.Errorf("メール送信: 『%s』のメールアドレス『%s』が正しくありません。", label, text)
	}
	for _, a := range addrs {
		if !plainLocalPart(a.Address) {
			return nil, fmt.Errorf("メール送信: 『%s』のメールアドレス『%s』は対応できない形式です（引用符が必要なローカル部は使えません）。", label, a.Address)
		}
	}
	return addrs, nil
}

// plainLocalPart はアドレスのローカル部が引用符なし（dot-atom）で表せるかを返す。
// 引用符つきローカル部はnet/mailが引用符を外してしまい、SMTPへそのまま渡せない。
func plainLocalPart(addr string) bool {
	at := strings.LastIndex(addr, "@")
	if at <= 0 {
		return false
	}
	local := addr[:at]
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	for i := 0; i < len(local); i++ {
		c := local[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-/=?^_`{|}~.", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// stringList は文字列または配列の値を、空要素を除いた文字列の一覧にする。
func stringList(dict *value.Dict, key string) ([]string, error) {
	v, ok := dictValue(dict, key)
	if !ok {
		return nil, nil
	}
	var out []string
	add := func(s string) {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	if arr, ok := v.Array(); ok {
		for i := 0; i < arr.Len(); i++ {
			item, ok := arr.Get(i).String()
			if !ok {
				return nil, fmt.Errorf("メール送信: 『%s』は文字列または文字列の配列で指定してください。", key)
			}
			add(item)
		}
		return out, nil
	}
	if s, ok := v.String(); ok {
		add(s)
		return out, nil
	}
	return nil, fmt.Errorf("メール送信: 『%s』は文字列または文字列の配列で指定してください。", key)
}

func dictValue(dict *value.Dict, key string) (value.Value, bool) {
	v, ok := dict.Get(key)
	if !ok || v.Kind() == value.KindUndefined || v.Kind() == value.KindNull {
		return value.Undefined(), false
	}
	return v, true
}

func dictString(dict *value.Dict, key string) string {
	v, ok := dictValue(dict, key)
	if !ok {
		return ""
	}
	return value.ToString(v)
}

func hasCRLF(s string) bool { return strings.ContainsAny(s, "\r\n") }

// buildMessage はヘッダーと本文（必要なら添付つきmultipart）を組み立てる。
func buildMessage(m *message, now time.Time) ([]byte, error) {
	var buf bytes.Buffer
	header := func(name, val string) { buf.WriteString(name + ": " + val + "\r\n") }

	header("From", m.from.String())
	header("To", joinAddresses(m.to))
	if len(m.cc) > 0 {
		header("Cc", joinAddresses(m.cc))
	}
	if subject := foldHeader("Subject: ", mime.BEncoding.Encode("UTF-8", m.subject)); strings.HasPrefix(subject, "\r\n ") {
		// 先頭の語が同じ行に収まらないときは "Subject:" だけの行にして継続行から始める
		buf.WriteString("Subject:" + subject + "\r\n")
	} else {
		header("Subject", subject)
	}
	header("Date", now.Format(time.RFC1123Z))
	header("MIME-Version", "1.0")

	textHeader := func(h textproto.MIMEHeader) {
		h.Set("Content-Type", "text/plain; charset=UTF-8")
		h.Set("Content-Transfer-Encoding", "base64")
	}
	body := encodeBase64Lines([]byte(normalizeCRLF(m.body)))

	if len(m.attachment) == 0 {
		header("Content-Type", "text/plain; charset=UTF-8")
		header("Content-Transfer-Encoding", "base64")
		buf.WriteString("\r\n")
		buf.WriteString(body)
		return buf.Bytes(), nil
	}

	boundary, err := newBoundary()
	if err != nil {
		return nil, fmt.Errorf("メール送信: 区切り文字列を生成できません: %w", err)
	}
	header("Content-Type", mime.FormatMediaType("multipart/mixed", map[string]string{"boundary": boundary}))
	buf.WriteString("\r\n")

	w := multipart.NewWriter(&buf)
	if err := w.SetBoundary(boundary); err != nil {
		return nil, err
	}
	h := textproto.MIMEHeader{}
	textHeader(h)
	pw, err := w.CreatePart(h)
	if err != nil {
		return nil, err
	}
	if _, err := pw.Write([]byte(body)); err != nil {
		return nil, err
	}
	for _, a := range m.attachment {
		ctype := http.DetectContentType(a.data)
		mediaType, params, err := mime.ParseMediaType(ctype)
		if err != nil {
			mediaType, params = "application/octet-stream", map[string]string{}
		}
		params["name"] = a.name
		typeHeader := mime.FormatMediaType(mediaType, params)
		disp := mime.FormatMediaType("attachment", map[string]string{"filename": a.name})
		if typeHeader == "" || disp == "" {
			return nil, fmt.Errorf("メール送信: 添付ファイル名『%s』を扱えません。", a.name)
		}
		ah := textproto.MIMEHeader{}
		ah.Set("Content-Type", typeHeader)
		ah.Set("Content-Transfer-Encoding", "base64")
		ah.Set("Content-Disposition", disp)
		aw, err := w.CreatePart(ah)
		if err != nil {
			return nil, err
		}
		if _, err := aw.Write([]byte(encodeBase64Lines(a.data))); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// maxHeaderLine は件名などの物理行の目安（RFC 5322 の推奨78文字以内）。
const maxHeaderLine = 76

// foldHeader はエンコード済みの値を単語（encoded-word）の境界で折り返し、
// 継続行（"\r\n "）を挿入する。prefix は先頭行の "名前: " 部分で、桁数の計算にだけ使う。
// 1語が長すぎる場合は無理に割らないが、先頭の語が先頭行に収まらないときは継続行から始める。
func foldHeader(prefix, encoded string) string {
	words := strings.Fields(strings.ReplaceAll(encoded, "\r\n", " "))
	var sb strings.Builder
	lineLen := len(prefix)
	for i, w := range words {
		switch {
		case i == 0:
			if lineLen+len(w) > maxHeaderLine {
				sb.WriteString("\r\n ")
				lineLen = 1
			}
		case lineLen+1+len(w) > maxHeaderLine:
			sb.WriteString("\r\n ")
			lineLen = 1
		default:
			sb.WriteString(" ")
			lineLen++
		}
		sb.WriteString(w)
		lineLen += len(w)
	}
	return sb.String()
}

// joinAddresses はアドレスをヘッダー用に連結する（表示名はRFC 2047でエンコードされる）。
func joinAddresses(addrs []*mail.Address) string {
	parts := make([]string, len(addrs))
	for i, a := range addrs {
		parts[i] = a.String()
	}
	return strings.Join(parts, ",\r\n ")
}

// normalizeCRLF は本文の改行をCRLFへ揃える。
func normalizeCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// encodeBase64Lines はbase64を76桁ごとにCRLFで折り返す（末尾もCRLF）。
func encodeBase64Lines(data []byte) string {
	enc := base64.StdEncoding.EncodeToString(data)
	var sb strings.Builder
	for len(enc) > 76 {
		sb.WriteString(enc[:76])
		sb.WriteString("\r\n")
		enc = enc[76:]
	}
	if len(enc) > 0 {
		sb.WriteString(enc)
		sb.WriteString("\r\n")
	}
	return sb.String()
}

func newBoundary() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "nako-" + hex.EncodeToString(b[:]), nil
}

// deliver はSMTPサーバーへ接続して1通送る。エラー文面からはパスワードを取り除く。
func deliver(cfg config, password string, m *message, raw []byte) error {
	// 平文のほか、AUTH PLAIN のBase64認証データがエラー応答に含まれても漏れないようにする
	var secrets []string
	if password != "" {
		secrets = append(secrets,
			base64.StdEncoding.EncodeToString([]byte("\x00"+cfg.user+"\x00"+password)),
			base64.StdEncoding.EncodeToString([]byte(password)),
			password,
		)
	}
	scrub := func(err error) string {
		s := err.Error()
		for _, secret := range secrets {
			s = strings.ReplaceAll(s, secret, "****")
		}
		return s
	}
	addr := net.JoinHostPort(cfg.host, strconv.Itoa(cfg.port))
	connErr := func(err error) error {
		return fmt.Errorf("メール送信: SMTPサーバー %s に接続できません: %s", addr, scrub(err))
	}

	dialer := &net.Dialer{Timeout: dialTimeout}
	var conn net.Conn
	var err error
	if cfg.encryption == encSSL {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: cfg.host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return connErr(err)
	}
	_ = conn.SetDeadline(time.Now().Add(sessionTimeout))
	client, err := smtp.NewClient(conn, cfg.host)
	if err != nil {
		_ = conn.Close()
		return connErr(err)
	}
	defer client.Close()

	if cfg.encryption == encStartTLS {
		// Extension は EHLO の失敗を飲み込むため、先に EHLO の成否を確かめる
		if err := client.Hello("localhost"); err != nil {
			return connErr(err)
		}
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("メール送信: SMTPサーバー %s は STARTTLS に対応していません（暗号化なしでは送信しません。『暗号化』に \"なし\" を指定すると平文で送れます）。", addr)
		}
		if err := client.StartTLS(&tls.Config{ServerName: cfg.host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("メール送信: STARTTLS を開始できません: %s", scrub(err))
		}
	}
	if cfg.user != "" {
		auth := smtp.PlainAuth("", cfg.user, password, cfg.host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("メール送信: SMTP認証に失敗しました（ユーザー『%s』）: %s", cfg.user, scrub(err))
		}
	}
	if err := client.Mail(m.from.Address); err != nil {
		return fmt.Errorf("メール送信: 差出人が受け付けられませんでした: %s", scrub(err))
	}
	for _, rcpt := range m.envelope {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("メール送信: 宛先『%s』が受け付けられませんでした: %s", rcpt, scrub(err))
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("メール送信: 本文の送信を開始できません: %s", scrub(err))
	}
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return fmt.Errorf("メール送信: 本文を送信できません: %s", scrub(err))
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("メール送信: 送信が完了しませんでした: %s", scrub(err))
	}
	_ = client.Quit()
	return nil
}
