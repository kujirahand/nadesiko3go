package nodelib

import (
	"crypto/md5"
	crand "crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	mrand "math/rand/v2"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

func cryptoCommands(m map[string]stdlib.Command) {
	m["ハッシュ関数一覧取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		algos := []string{"md5", "sha1", "sha256", "sha384", "sha512"}
		items := make([]value.Value, len(algos))
		for i, a := range algos {
			items[i] = value.String(a)
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}}

	m["ハッシュ値計算"] = stdlib.Command{
		// 旧形式『SをALGで』と本家形式『SをALGのENCで』の両方を受ける
		Josi:     [][]string{{"を", "の"}, {"の", "で"}, {"で"}},
		Optional: []bool{false, true, true},
		Compact:  true,
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			// 文字列はUTF-8、数値配列はバイト列として扱う
			text, err := anyBytes(stdlib.Arg(a, 0))
			if err != nil {
				return value.Undefined(), err
			}
			// 引数は位置どおりに解釈する(第2引数=ALG、第3引数=ENC)。
			// 助詞形式の旧形式はパーサーが [S, ALG, 未定義] に詰め直して渡す。
			algo, enc := "sha256", "hex"
			if v := stdlib.Arg(a, 1); v.Kind() != value.KindUndefined {
				if raw := value.ToString(v); raw != "" {
					// 正規化後に空になる(例: 「---」)場合も既定値に倒さず未対応エラーにする
					algo = normalizeHashAlgo(raw)
				}
			}
			// ALG(第2引数)を先に検証・確定してからENC(第3引数)を検証する
			var h hash.Hash
			switch algo {
			case "md5":
				h = md5.New()
			case "sha1":
				h = sha1.New()
			case "sha256":
				h = sha256.New()
			case "sha384":
				h = sha512.New384()
			case "sha512":
				h = sha512.New()
			default:
				return value.Undefined(), fmt.Errorf("未対応のハッシュ関数『%s』です。", algo)
			}
			if v := stdlib.Arg(a, 2); v.Kind() != value.KindUndefined {
				enc = normalizeHashEnc(value.ToString(v))
				if enc != "hex" && enc != "base64" {
					return value.Undefined(), fmt.Errorf("未対応のエンコーディング『%s』です。hexかbase64を指定してください。", value.ToString(v))
				}
			}
			h.Write(text)
			sum := h.Sum(nil)
			if enc == "base64" {
				return value.String(base64.StdEncoding.EncodeToString(sum)), nil
			}
			return value.String(hex.EncodeToString(sum)), nil
		},
	}

	m["ランダムUUID生成"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		var uuid [16]byte
		if _, err := crand.Read(uuid[:]); err != nil {
			return value.Undefined(), err
		}
		// UUID v4 format
		uuid[6] = (uuid[6] & 0x0f) | 0x40
		uuid[8] = (uuid[8] & 0x3f) | 0x80
		s := fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
			uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16])
		return value.String(s), nil
	}}

	m["ランダム配列生成"] = stdlib.Command{
		Josi: [][]string{{"の", "を"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			n := int(value.ToNumber(stdlib.Arg(a, 0)))
			if n <= 0 {
				return value.ArrayValue(value.NewArray()), nil
			}
			perm := mrand.Perm(n)
			items := make([]value.Value, n)
			for i, v := range perm {
				items[i] = value.Number(float64(v + 1))
			}
			return value.ArrayValue(value.NewArray(items...)), nil
		},
	}
}
