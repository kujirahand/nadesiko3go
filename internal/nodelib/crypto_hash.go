package nodelib

import "strings"

// normalizeHashAlgo はアルゴリズム名を小文字化し、空白とハイフンを除く(sha-256 → sha256)。
func normalizeHashAlgo(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "-", "")
}

// normalizeHashEnc はエンコーディング名を小文字化し、前後の空白を除く。
func normalizeHashEnc(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
