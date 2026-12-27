package nodelib_test

import (
	"strings"
	"testing"
)

const (
	helloSHA256Hex = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	worldSHA256Hex = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
	worldSHA256B64 = "uU0nuZNNPgilLlLX2n2r+sSE7+N6U4DukIj3rOLvzek="
	sha256Of12345  = "5994471abb01112afcc18159f6cc74b4f511b99806da59b3caf5a9c173cacfc5"
	helloMD5Hex    = "5d41402abc4b2a76b9719d911017c592"
)

func TestHashValueForms(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{"旧形式 で", "「hello」を「sha256」でハッシュ値計算を表示", helloSHA256Hex},
		{"旧形式 変数代入", "A=「hello」の「sha256」でハッシュ値計算\nAを表示", helloSHA256Hex},
		{"旧形式 Sがのを持つ md5", "B=「hello」の「md5」でハッシュ値計算\nBを表示", helloMD5Hex},
		{"旧形式 の終わり", "「hello」を「md5」のハッシュ値計算を表示", helloMD5Hex},
		{"新形式 base64", "「hello world」を「sha256」の「base64」でハッシュ値計算を表示", worldSHA256B64},
		{"新形式 hex", "「hello world」を「sha256」の「hex」でハッシュ値計算を表示", worldSHA256Hex},
		{"1引数は既定sha256", "「12345」をハッシュ値計算を表示", sha256Of12345},
		{"直前の結果が残っていても既定sha256", "「abc」を「md5」でハッシュ値計算\n「12345」をハッシュ値計算を表示", sha256Of12345},
		{"カッコ 2引数", "ハッシュ値計算(「hello」,「sha256」)を表示", helloSHA256Hex},
		{"カッコ 3引数", "ハッシュ値計算(「hello world」,「sha256」,「base64」)を表示", worldSHA256B64},
		{"カッコ 1引数", "ハッシュ値計算(「12345」)を表示", sha256Of12345},
		{"ハイフン表記", "「hello」を「sha-256」でハッシュ値計算を表示", helloSHA256Hex},
		{"大文字", "「hello」を「SHA-256」の「HEX」でハッシュ値計算を表示", helloSHA256Hex},
		{"外側の引数を奪わない", "「a」で「hello」を「md5」でハッシュ値計算を区切を表示", "5d41402,bc4b2,76b9719d911017c592"},
		{"旧形式 SとALGが両方の", "「hello」の「md5」のハッシュ値計算して表示", helloMD5Hex},
		{"新形式 Sがの", "「hello」の「sha256」の「base64」でハッシュ値計算して表示", "LPJNul+wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ="},
		{"逆順 ALGが先", "「md5」で「hello」をハッシュ値計算して表示", helloMD5Hex},
		{"それ補完 で", "それ=「hello」\n「md5」でハッシュ値計算して表示", helloMD5Hex},
		{"それ補完 の", "それ=「hello」\n「md5」のハッシュ値計算して表示", helloMD5Hex},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runIn(t, t.TempDir(), tt.code); got != tt.want {
				t.Errorf("%s\n got %q\nwant %q", tt.code, got, tt.want)
			}
		})
	}
}

func TestHashValueErrors(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{"未知のALG", "「hello」を「foo」の「hex」でハッシュ値計算を表示", "未対応のハッシュ関数"},
		{"1引数 Sがのを持つ(本家と同じくSは第2引数)", "「12345」のハッシュ値計算を表示", "未対応のハッシュ関数『12345』です。"},
		{"旧形式の未知のALG", "「hello」を「foo」でハッシュ値計算を表示", "未対応のハッシュ関数『foo』です。"},
		{"新形式の未知のENC", "「hello」を「sha256」の「foo」でハッシュ値計算を表示", "未対応のエンコーディング『foo』です。"},
		{"カッコ ALGをENCに置いた", "ハッシュ値計算(「hello」,「sha256」,「md5」)を表示", "未対応のエンコーディング『md5』です。"},
		{"カッコ 両方未知はALGのエラー", "ハッシュ値計算(「hello」,「foo」,「bar」)を表示", "未対応のハッシュ関数『foo』です。"},
		{"助詞形式 ENCにALG名", "「hello」を「sha512」の「sha1」でハッシュ値計算を表示", "未対応のエンコーディング『sha1』です。"},
		{"ALGが記号だけ", "ハッシュ値計算(「hello」,「---」)を表示", "未対応のハッシュ関数『』です。"},
		{"ENCが空文字列", "ハッシュ値計算(「hello」,「sha256」,「」)を表示", "未対応のエンコーディング『』です。"},
		{"カッコ 0引数", "ハッシュ値計算()を表示", "1～3個の引数"},
		{"カッコ 4引数", "ハッシュ値計算(「a」,「b」,「c」,「d」)を表示", "1～3個の引数"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runInResult(t, t.TempDir(), tt.code)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("%s\n err = %v, want %q を含むエラー", tt.code, err, tt.want)
			}
		})
	}
}
