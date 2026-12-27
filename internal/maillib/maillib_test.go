package maillib_test

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/maillib"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// ---- フェイクSMTPサーバー（STARTTLSは広告しない） ----

type received struct {
	from  string
	rcpts []string
	data  string
}

// fakeOpts はサーバー起動前に決める設定（起動後は読み取り専用なので競合しない）。
type fakeOpts struct {
	advAuth    bool
	rejectAuth bool
	authReply  string      // 認証拒否時の応答行（空なら既定の535）
	tlsConfig  *tls.Config // 指定するとTLS（暗黙SSL）で待ち受ける
}

type fakeServer struct {
	ln   net.Listener
	opts fakeOpts
	mu   sync.Mutex
	// 以下は mu で保護する
	conns    int
	msgs     []received
	authData []string // AUTH PLAIN の Base64 データ
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	return newFakeServerWith(t, fakeOpts{})
}

func newFakeServerWith(t *testing.T, opts fakeOpts) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if opts.tlsConfig != nil {
		ln = tls.NewListener(ln, opts.tlsConfig)
	}
	s := &fakeServer{ln: ln, opts: opts}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns++
			s.mu.Unlock()
			go s.handle(c)
		}
	}()
	return s
}

func (s *fakeServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fakeServer) connCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns
}

func (s *fakeServer) messages() []received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]received(nil), s.msgs...)
}

func (s *fakeServer) authCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.authData)
}

// plainCredentials は記録した n 番目の AUTH PLAIN を復号して (ユーザー, パスワード) を返す。
func (s *fakeServer) plainCredentials(t *testing.T, n int) (string, string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if n >= len(s.authData) {
		t.Fatalf("AUTH の記録が足りない: %d 件", len(s.authData))
	}
	raw, err := base64.StdEncoding.DecodeString(s.authData[n])
	if err != nil {
		t.Fatalf("AUTH PLAIN のデータを復号できません: %v", err)
	}
	parts := strings.Split(string(raw), "\x00")
	if len(parts) != 3 {
		t.Fatalf("AUTH PLAIN の形式が想定外: %q", raw)
	}
	return parts[1], parts[2]
}

func angle(line string) string {
	i, j := strings.Index(line, "<"), strings.LastIndex(line, ">")
	if i < 0 || j < i {
		return ""
	}
	return line[i+1 : j]
}

func (s *fakeServer) handle(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(format string, a ...any) { fmt.Fprintf(c, format+"\r\n", a...) }
	say("220 fake ESMTP")
	var cur received
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		up := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(up, "EHLO"), strings.HasPrefix(up, "HELO"):
			say("250-fake")
			if s.opts.advAuth {
				say("250-AUTH PLAIN")
			}
			say("250 8BITMIME")
		case strings.HasPrefix(up, "AUTH"):
			s.mu.Lock()
			s.authData = append(s.authData, strings.TrimSpace(strings.TrimPrefix(line[len("AUTH"):], " PLAIN")))
			s.mu.Unlock()
			if s.opts.rejectAuth {
				if s.opts.authReply != "" {
					say("%s", s.opts.authReply)
				} else {
					say("535 5.7.8 authentication failed")
				}
			} else {
				say("235 ok")
			}
		case strings.HasPrefix(up, "MAIL FROM:"):
			cur = received{from: angle(line)}
			say("250 ok")
		case strings.HasPrefix(up, "RCPT TO:"):
			cur.rcpts = append(cur.rcpts, angle(line))
			say("250 ok")
		case up == "DATA":
			say("354 go")
			var sb strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				l = strings.TrimPrefix(l, ".")
				sb.WriteString(l)
			}
			cur.data = sb.String()
			s.mu.Lock()
			s.msgs = append(s.msgs, cur)
			s.mu.Unlock()
			say("250 queued")
		case up == "RSET", up == "NOOP":
			say("250 ok")
		case up == "QUIT":
			say("221 bye")
			return
		default:
			say("500 unknown")
		}
	}
}

// ---- ヘルパー ----

func dict(kv ...any) value.Value {
	d := value.NewDict()
	for i := 0; i < len(kv); i += 2 {
		d.Set(kv[i].(string), toValue(kv[i+1]))
	}
	return value.DictValue(d)
}

func toValue(v any) value.Value {
	switch x := v.(type) {
	case string:
		return value.String(x)
	case int:
		return value.Number(float64(x))
	case []string:
		items := make([]value.Value, len(x))
		for i, s := range x {
			items[i] = value.String(s)
		}
		return value.ArrayValue(value.NewArray(items...))
	case value.Value:
		return x
	}
	panic("unsupported")
}

func setupPlain(t *testing.T, p *maillib.Plugin, port int, extra ...any) {
	t.Helper()
	kv := append([]any{"ホスト", "127.0.0.1", "ポート", port, "暗号化", "なし", "差出人", "sender@example.com"}, extra...)
	if _, err := p.Impls()["メール設定"](nil, []value.Value{dict(kv...)}); err != nil {
		t.Fatal(err)
	}
}

func send(p *maillib.Plugin, kv ...any) error {
	_, err := p.Impls()["メール送信"](nil, []value.Value{dict(kv...)})
	return err
}

func parse(t *testing.T, raw string) *mail.Message {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("メッセージを解析できません: %v\n%s", err, raw)
	}
	return m
}

func decodeB64(t *testing.T, s string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		t.Fatalf("base64を復号できません: %v", err)
	}
	return string(b)
}

// ---- テスト ----

func TestSendBasicEnvelopeAndEncoding(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())

	body := "こんにちは、世界。\nこれは本文です。"
	err := send(p,
		"宛先", []string{"to1@example.com", "山田 <to2@example.com>"},
		"CC", "cc@example.com",
		"BCC", "bcc@example.com",
		"件名", "日本語の件名テスト",
		"本文", body,
	)
	if err != nil {
		t.Fatal(err)
	}
	msgs := srv.messages()
	if len(msgs) != 1 {
		t.Fatalf("受信数 = %d", len(msgs))
	}
	got := msgs[0]
	if got.from != "sender@example.com" {
		t.Errorf("MAIL FROM = %q", got.from)
	}
	wantRcpts := "to1@example.com,to2@example.com,cc@example.com,bcc@example.com"
	if strings.Join(got.rcpts, ",") != wantRcpts {
		t.Errorf("RCPT = %v, want %s", got.rcpts, wantRcpts)
	}
	if strings.Contains(got.data, "bcc@example.com") {
		t.Errorf("BCC がメッセージに現れている:\n%s", got.data)
	}
	m := parse(t, got.data)
	if m.Header.Get("Date") == "" {
		t.Error("Date ヘッダーが無い")
	}
	if !strings.Contains(m.Header.Get("Cc"), "cc@example.com") {
		t.Errorf("Cc = %q", m.Header.Get("Cc"))
	}
	rawSubject := m.Header.Get("Subject")
	if !strings.HasPrefix(rawSubject, "=?UTF-8?b?") && !strings.HasPrefix(rawSubject, "=?UTF-8?B?") {
		t.Errorf("件名がRFC 2047(B)でエンコードされていない: %q", rawSubject)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(rawSubject)
	if err != nil || subject != "日本語の件名テスト" {
		t.Errorf("件名の復号 = %q, %v", subject, err)
	}
	if ct := m.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") || !strings.Contains(strings.ToLower(ct), "utf-8") {
		t.Errorf("Content-Type = %q", ct)
	}
	if m.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Errorf("Content-Transfer-Encoding = %q", m.Header.Get("Content-Transfer-Encoding"))
	}
	raw, _ := io.ReadAll(m.Body)
	decoded := decodeB64(t, string(raw))
	if strings.ReplaceAll(decoded, "\r\n", "\n") != body {
		t.Errorf("本文の復号 = %q", decoded)
	}
}

func TestSendLongSubjectRoundTrip(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	subject := strings.Repeat("長い件名のテスト", 12)
	if err := send(p, "宛先", "to@example.com", "件名", subject, "本文", "x"); err != nil {
		t.Fatal(err)
	}
	m := parse(t, srv.messages()[0].data)
	got, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || got != subject {
		t.Errorf("長い件名の復号 = %q, %v", got, err)
	}
}

func TestSendWithAttachment(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())

	dir := t.TempDir()
	path := filepath.Join(dir, "日本語ファイル.txt")
	content := "添付ファイルの中身\n二行目 " + strings.Repeat("あ", 200)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	err := send(p, "宛先", "to@example.com", "件名", "添付あり", "本文", "本文です", "添付", []string{path})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, srv.messages()[0].data)
	mt, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" || params["boundary"] == "" {
		t.Fatalf("Content-Type = %q (%v)", m.Header.Get("Content-Type"), err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])

	textPart, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if textPart.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Errorf("本文パートの転送エンコーディング = %q", textPart.Header.Get("Content-Transfer-Encoding"))
	}
	tb, _ := io.ReadAll(textPart)
	if decodeB64(t, string(tb)) != "本文です" {
		t.Errorf("本文パート = %q", decodeB64(t, string(tb)))
	}

	attPart, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	disp, dparams, err := mime.ParseMediaType(attPart.Header.Get("Content-Disposition"))
	if err != nil || disp != "attachment" {
		t.Fatalf("Content-Disposition = %q (%v)", attPart.Header.Get("Content-Disposition"), err)
	}
	if dparams["filename"] != "日本語ファイル.txt" {
		t.Errorf("ファイル名の往復 = %q", dparams["filename"])
	}
	if attPart.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Errorf("添付の転送エンコーディング = %q", attPart.Header.Get("Content-Transfer-Encoding"))
	}
	if ct := attPart.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("添付のContent-Type = %q", ct)
	}
	ab, _ := io.ReadAll(attPart)
	if decodeB64(t, string(ab)) != content {
		t.Error("添付内容が往復で一致しない")
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Errorf("パートが多すぎる: %v", err)
	}
}

func TestMissingAttachmentFailsBeforeConnect(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	err := send(p, "宛先", "to@example.com", "本文", "x", "添付", []string{filepath.Join(t.TempDir(), "無い.txt")})
	if err == nil || !strings.Contains(err.Error(), "添付") {
		t.Fatalf("エラーになるはず: %v", err)
	}
	if n := srv.connCount(); n != 0 {
		t.Errorf("接続してしまった: %d", n)
	}
}

func TestHeaderInjectionRejected(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	cases := map[string][]any{
		"件名":   {"宛先", "to@example.com", "件名", "a\r\nBcc: evil@example.com"},
		"件名LF": {"宛先", "to@example.com", "件名", "a\nBcc: evil@example.com"},
		"宛先":   {"宛先", "to@example.com\r\nBcc: evil@example.com"},
		"CC":   {"宛先", "to@example.com", "CC", []string{"cc@example.com\nX: y"}},
		"BCC":  {"宛先", "to@example.com", "BCC", "b@example.com\rX: y"},
		"差出人":  {"宛先", "to@example.com", "差出人", "a@example.com\r\nX: y"},
	}
	for name, kv := range cases {
		if err := send(p, kv...); err == nil {
			t.Errorf("%s: 改行を含むのにエラーにならない", name)
		}
	}
	if n := srv.connCount(); n != 0 {
		t.Errorf("接続してしまった: %d", n)
	}
}

func TestInvalidAddressRejected(t *testing.T) {
	p := maillib.New()
	setupPlain(t, p, 1)
	if err := send(p, "宛先", "not-an-address"); err == nil {
		t.Error("不正なアドレスがエラーにならない")
	}
	if err := send(p, "件名", "宛先なし"); err == nil {
		t.Error("宛先なしがエラーにならない")
	}
}

func TestSendWithoutSetupFails(t *testing.T) {
	p := maillib.New()
	err := send(p, "宛先", "to@example.com", "本文", "x")
	if err == nil || !strings.Contains(err.Error(), "メール設定") {
		t.Fatalf("未設定エラーになるはず: %v", err)
	}
}

func TestSetupValidationKeepsOldConfig(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	bad := []value.Value{
		dict("ホスト", ""),
		dict("ホスト", "h", "ポート", 0),
		dict("ホスト", "h", "ポート", 70000),
		dict("ホスト", "h", "ポート", value.Number(25.5)),
		dict("ホスト", "h", "暗号化", "plain"),
	}
	for i, d := range bad {
		if _, err := p.Impls()["メール設定"](nil, []value.Value{d}); err == nil {
			t.Errorf("不正な設定[%d]がエラーにならない", i)
		}
	}
	if _, err := p.Impls()["メール設定"](nil, []value.Value{value.String("x")}); err == nil {
		t.Error("辞書以外がエラーにならない")
	}
	// 元の設定のまま送信できる
	if err := send(p, "宛先", "to@example.com", "本文", "x"); err != nil {
		t.Fatalf("検証エラー後に元の設定が壊れた: %v", err)
	}
}

func TestStartTLSRequiredWithoutServerSupport(t *testing.T) {
	srv := newFakeServer(t) // STARTTLSを広告しない
	p := maillib.New()
	cfg := dict("ホスト", "127.0.0.1", "ポート", srv.port(), "差出人", "s@example.com") // 既定=starttls
	if _, err := p.Impls()["メール設定"](nil, []value.Value{cfg}); err != nil {
		t.Fatal(err)
	}
	err := send(p, "宛先", "to@example.com", "本文", "x")
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("平文へ落とさずエラーになるはず: %v", err)
	}
	if len(srv.messages()) != 0 {
		t.Error("平文で送信されてしまった")
	}
}

func TestPasswordNotInErrors(t *testing.T) {
	const secret = "s3cr3t-P@ssw0rd"

	// 接続失敗（閉じたポート）
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closedPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	p := maillib.New()
	setupPlain(t, p, closedPort, "ユーザー", "user@example.com", "パスワード", secret)
	err := send(p, "宛先", "to@example.com", "本文", "x")
	if err == nil {
		t.Fatal("接続失敗のはずがエラーにならない")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("エラーにパスワードが含まれている: %v", err)
	}

	// 認証失敗（接続失敗と区別できること）
	srv := newFakeServerWith(t, fakeOpts{advAuth: true, rejectAuth: true})
	p2 := maillib.New()
	setupPlain(t, p2, srv.port(), "ユーザー", "user@example.com", "パスワード", secret)
	err = send(p2, "宛先", "to@example.com", "本文", "x")
	if err == nil {
		t.Fatal("認証失敗のはずがエラーにならない")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("エラーにパスワードが含まれている: %v", err)
	}
	if !strings.Contains(err.Error(), "認証") || strings.Contains(err.Error(), "接続できません") {
		t.Errorf("認証失敗と接続失敗が区別できない: %v", err)
	}
	if srv.authCount() != 1 {
		t.Errorf("AUTH の試行回数 = %d", srv.authCount())
	}
}

// サーバーが認証失敗の応答に平文パスワードやBase64認証データを含めても、エラーに出ない。
func TestPasswordNotInErrorsWhenServerEchoesCredentials(t *testing.T) {
	const secret = "s3cr3t-P@ssw0rd"
	const user = "user@example.com"
	b64Pass := base64.StdEncoding.EncodeToString([]byte(secret))
	b64Plain := base64.StdEncoding.EncodeToString([]byte("\x00" + user + "\x00" + secret))
	srv := newFakeServerWith(t, fakeOpts{
		advAuth:    true,
		rejectAuth: true,
		authReply:  fmt.Sprintf("535 5.7.8 bad %s / %s / %s", secret, b64Pass, b64Plain),
	})
	p := maillib.New()
	setupPlain(t, p, srv.port(), "ユーザー", user, "パスワード", secret)
	err := send(p, "宛先", "to@example.com", "本文", "x")
	if err == nil {
		t.Fatal("認証失敗のはずがエラーにならない")
	}
	for name, leak := range map[string]string{"平文": secret, "Base64(パスワード)": b64Pass, "Base64(認証データ)": b64Plain} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("エラーに%sが含まれている: %v", name, err)
		}
	}
	if !strings.Contains(err.Error(), "認証") {
		t.Errorf("認証失敗の文面になっていない: %v", err)
	}
}

func TestAuthSuccessAndEnvPassword(t *testing.T) {
	srv := newFakeServerWith(t, fakeOpts{advAuth: true})
	t.Setenv(maillib.EnvPassword, "from-env")
	p := maillib.New()
	setupPlain(t, p, srv.port(), "ユーザー", "user@example.com") // パスワード無し→環境変数
	if err := send(p, "宛先", "to@example.com", "本文", "x"); err != nil {
		t.Fatal(err)
	}
	if srv.authCount() != 1 || len(srv.messages()) != 1 {
		t.Errorf("authCount=%d msgs=%d", srv.authCount(), len(srv.messages()))
	}
	if user, pass := srv.plainCredentials(t, 0); user != "user@example.com" || pass != "from-env" {
		t.Errorf("AUTH PLAIN = (%q, %q)、環境変数のパスワードが使われていない", user, pass)
	}
	// 差出人は設定の差出人が優先される
	if got := srv.messages()[0].from; got != "sender@example.com" {
		t.Errorf("MAIL FROM = %q", got)
	}

	// パスワードがどこにも無ければ接続前にエラー
	t.Setenv(maillib.EnvPassword, "")
	srv2 := newFakeServerWith(t, fakeOpts{advAuth: true})
	p2 := maillib.New()
	setupPlain(t, p2, srv2.port(), "ユーザー", "user@example.com")
	if err := send(p2, "宛先", "to@example.com", "本文", "x"); err == nil {
		t.Error("パスワード無しがエラーにならない")
	}
	if srv2.connCount() != 0 {
		t.Error("パスワード無しなのに接続した")
	}
}

// 設定辞書のパスワードは環境変数より優先される。
func TestConfigPasswordOverridesEnv(t *testing.T) {
	srv := newFakeServerWith(t, fakeOpts{advAuth: true})
	t.Setenv(maillib.EnvPassword, "from-env")
	p := maillib.New()
	setupPlain(t, p, srv.port(), "ユーザー", "user@example.com", "パスワード", "from-config")
	if err := send(p, "宛先", "to@example.com", "本文", "x"); err != nil {
		t.Fatal(err)
	}
	if _, pass := srv.plainCredentials(t, 0); pass != "from-config" {
		t.Errorf("使われたパスワード = %q, want from-config", pass)
	}
}

// 暗黙SSLを平文サーバーへ向けるとハンドシェイクに失敗し、メールは送られない。
func TestSSLAgainstPlainServerFails(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	cfg := dict("ホスト", "127.0.0.1", "ポート", srv.port(), "暗号化", "ssl", "差出人", "s@example.com")
	if _, err := p.Impls()["メール設定"](nil, []value.Value{cfg}); err != nil {
		t.Fatal(err)
	}
	if err := send(p, "宛先", "to@example.com", "本文", "x"); err == nil {
		t.Fatal("平文サーバーへのSSLがエラーにならない")
	}
	if len(srv.messages()) != 0 {
		t.Error("TLS失敗なのにメールが渡った")
	}
}

// 自己署名証明書のサーバーは検証に失敗し、メールは送られない。
func TestSSLRejectsSelfSignedCertificate(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := newFakeServerWith(t, fakeOpts{tlsConfig: &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}})
	p := maillib.New()
	cfg := dict("ホスト", "127.0.0.1", "ポート", srv.port(), "暗号化", "ssl", "差出人", "s@example.com")
	if _, err := p.Impls()["メール設定"](nil, []value.Value{cfg}); err != nil {
		t.Fatal(err)
	}
	err = send(p, "宛先", "to@example.com", "本文", "x")
	if err == nil {
		t.Fatal("自己署名証明書がエラーにならない")
	}
	if !strings.Contains(err.Error(), "certificate") && !strings.Contains(err.Error(), "x509") {
		t.Errorf("証明書エラーになっていない: %v", err)
	}
	if len(srv.messages()) != 0 {
		t.Error("証明書検証に失敗したのにメールが渡った")
	}
}

func TestLongSubjectIsFolded(t *testing.T) {
	cases := map[string]string{
		"日本語":   strings.Repeat("長い件名のテスト", 12),
		"ASCII": strings.TrimSpace(strings.Repeat("long subject words ", 20)),
	}
	for name, subject := range cases {
		srv := newFakeServer(t)
		p := maillib.New()
		setupPlain(t, p, srv.port())
		if err := send(p, "宛先", "to@example.com", "件名", subject, "本文", "x"); err != nil {
			t.Fatal(err)
		}
		data := srv.messages()[0].data
		inSubject := false
		for _, line := range strings.Split(data, "\r\n") {
			if len(line) > 998 {
				t.Errorf("%s: 998文字を超える行がある (%d)", name, len(line))
			}
			switch {
			case strings.HasPrefix(line, "Subject:"):
				inSubject = true
			case inSubject && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")):
			default:
				inSubject = false
			}
			if inSubject && len(line) > 78 {
				t.Errorf("%s: 件名の行が78文字を超える (%d): %q", name, len(line), line)
			}
		}
		m := parse(t, data)
		got, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
		if err != nil || got != subject {
			t.Errorf("%s: 件名の復号 = %q, %v", name, got, err)
		}
	}
}

// EHLOで通信障害が起きたとき、STARTTLS非対応とは表示しない。
func TestEHLOFailureIsNotReportedAsNoStartTLS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprint(c, "220 hi\r\n")
		_, _ = bufio.NewReader(c).ReadString('\n') // EHLO を受けたら応答せず切断
	}()
	p := maillib.New()
	cfg := dict("ホスト", "127.0.0.1", "ポート", ln.Addr().(*net.TCPAddr).Port, "差出人", "s@example.com")
	if _, err := p.Impls()["メール設定"](nil, []value.Value{cfg}); err != nil {
		t.Fatal(err)
	}
	err = send(p, "宛先", "to@example.com", "本文", "x")
	if err == nil {
		t.Fatal("エラーになるはず")
	}
	if strings.Contains(err.Error(), "STARTTLS に対応していません") {
		t.Errorf("通信障害がSTARTTLS非対応と表示された: %v", err)
	}
}

func TestQuotedLocalPartRejectedBeforeConnect(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	for _, to := range []string{`"foo bar"@example.com`, `"a@b"@example.com`, `.a@example.com`, `a..b@example.com`} {
		if err := send(p, "宛先", to, "本文", "x"); err == nil {
			t.Errorf("%s がエラーにならない", to)
		}
	}
	if err := send(p, "宛先", "first.last+tag_1%x@example.com", "本文", "x"); err != nil {
		t.Errorf("通常のアドレスが拒否された: %v", err)
	}
	if n := srv.connCount(); n != 1 {
		t.Errorf("接続数 = %d (通常アドレスの1回だけのはず)", n)
	}
}

func TestNonStringArrayElementRejected(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	nums := value.ArrayValue(value.NewArray(value.Number(123)))
	if err := send(p, "宛先", "to@example.com", "本文", "x", "添付", nums); err == nil {
		t.Error("添付の数値要素がエラーにならない")
	}
	if err := send(p, "宛先", nums, "本文", "x"); err == nil {
		t.Error("宛先の数値要素がエラーにならない")
	}
	if n := srv.connCount(); n != 0 {
		t.Errorf("接続してしまった: %d", n)
	}
}

func TestDisplayNameNewlineRejected(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	if err := send(p, "宛先", "山田\r\nBcc: evil@example.com <to@example.com>", "本文", "x"); err == nil {
		t.Error("表示名の改行がエラーにならない")
	}
	if n := srv.connCount(); n != 0 {
		t.Errorf("接続してしまった: %d", n)
	}
}

// 改行を含む添付ファイル名はエンコードされ、余分なヘッダー行が混入しない。
func TestAttachmentNameNewlineDoesNotInjectHeaders(t *testing.T) {
	srv := newFakeServer(t)
	p := maillib.New()
	setupPlain(t, p, srv.port())
	path := filepath.Join(t.TempDir(), "x\nBcc: evil@example.com\r\nX-Evil: 1.txt")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Skipf("改行を含むファイル名を作れない環境: %v", err)
	}
	if err := send(p, "宛先", "to@example.com", "本文", "x", "添付", []string{path}); err != nil {
		t.Fatal(err)
	}
	data := srv.messages()[0].data
	for _, line := range strings.Split(data, "\r\n") {
		l := strings.ToLower(line)
		if strings.HasPrefix(l, "bcc:") || strings.HasPrefix(l, "x-evil:") {
			t.Errorf("余分なヘッダー行が混入した: %q", line)
		}
	}
	m := parse(t, data)
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	for i := 0; i < 2; i++ {
		part, err := mr.NextPart()
		if err != nil {
			t.Fatalf("パート%d: %v", i, err)
		}
		if part.Header.Get("Bcc") != "" || part.Header.Get("X-Evil") != "" {
			t.Errorf("パート%dに余分なヘッダーが混入した: %v", i, part.Header)
		}
	}
}

func TestFuncListHasCommands(t *testing.T) {
	list := maillib.New().FuncList()
	for _, name := range []string{"メール設定", "メール送信"} {
		item, ok := list[name]
		if !ok {
			t.Fatalf("%s が FuncList に無い", name)
		}
		if !item.ReturnNone || len(item.Josi) != 1 || item.Josi[0][0] != "を" {
			t.Errorf("%s のシグネチャが想定と違う: %+v", name, item)
		}
	}
}

// ---- なでしこソースからの実行 ----

func TestEndToEndFromNako(t *testing.T) {
	srv := newFakeServer(t)
	reg := stdlib.NewRegistry(maillib.New())
	code := fmt.Sprintf(`
S = {"ホスト": "127.0.0.1", "ポート": %d, "暗号化": "なし", "差出人": "me@example.com"}
Sをメール設定
M = {"宛先": "you@example.com", "件名": "テスト件名", "本文": "こんにちは"}
Mをメール送信
`, srv.port())
	prog, err := vm.CompileWithRegistryFile(code, "mail_test.nako3", "", reg)
	if err != nil {
		t.Fatal(err)
	}
	machine := vm.New(prog, reg, &vm.Collector{}, vm.DefaultOptions())
	if err := machine.Run(); err != nil {
		t.Fatal(err)
	}
	msgs := srv.messages()
	if len(msgs) != 1 {
		t.Fatalf("受信数 = %d", len(msgs))
	}
	if msgs[0].from != "me@example.com" || strings.Join(msgs[0].rcpts, ",") != "you@example.com" {
		t.Errorf("封筒 = %+v", msgs[0])
	}
	m := parse(t, msgs[0].data)
	subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	raw, _ := io.ReadAll(m.Body)
	if subject != "テスト件名" || decodeB64(t, string(raw)) != "こんにちは" {
		t.Errorf("件名=%q 本文=%q", subject, decodeB64(t, string(raw)))
	}
}
