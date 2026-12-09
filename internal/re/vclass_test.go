package re_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/re"
)

func TestVClassSyntaxError(t *testing.T) {
	cases := map[string]string{
		"/[^^^]/v":        "^^",
		"/[[a!!]b]/v":     "!!",
		"/[a!!]/gv":       "!!",
		"/[a!!]/vg":       "!!",
		"/[\\\\q{ab}]/v":  "{", // q はリテラルだが、後続する波括弧は禁止。
		"/[\\x{21}!~~]/v": "~~",
		"/[\\p{L}a!!]/v":  "!!",
	}
	// ECMAScript の全予約二重記号から #401 で処理する && を除く。
	for _, c := range "!#$%*+,.:;<=>?@^\x60~" {
		token := strings.Repeat(string(c), 2)
		cases["/[a"+token+"]/v"] = token
	}
	for _, c := range "(){}/|" {
		token := string(c)
		cases["/[a"+token+"b]/v"] = token
	}
	for pattern, token := range cases {
		_, err := re.Compile(pattern)
		var syntax *re.VClassSyntaxError
		if !errors.As(err, &syntax) || syntax.Token != token || errors.Is(err, re.ErrUnsupported) {
			t.Errorf("Compile(%q) = %v, want VClassSyntaxError token %q", pattern, err, token)
		}
	}
}

func TestVClassPunctuationControls(t *testing.T) {
	for _, pattern := range []string{
		"/[a-z]/v", "/a!!/v", "/(ab){2}|c/v", "/[a!!]/u", "/[a!!]/",
		"/[!&#+]/v", "/[^^]a&&b/v", "/[a]!!/v",
		"/[\\!\\!]/v", "/[\\!!]/v", "/[\\(\\)\\{\\}\\/\\|]/v",
		"/[\\]]!!/v", "/[\\[]!!/v", "/[\\u0021\\u0021]/v",
		"/[\\p{L}a]/v", "/[\\P{L}a]/v", "/[\\x{21}\\x{21}]/v",
	} {
		if _, err := re.Compile(pattern); err != nil {
			t.Errorf("Compile(%q) = %v, want success", pattern, err)
		}
	}

	// 波括弧付き Unicode エスケープを記号エラーと誤認しない。
	// RE2 が \u{...} を受け付けるかどうかは今回の対象外。
	_, err := re.Compile("/[\\u{21}\\u{21}]/v")
	var syntax *re.VClassSyntaxError
	if errors.As(err, &syntax) {
		t.Errorf("Unicode escape misclassified: %v", err)
	}

	// 集合演算の未対応エラーを記号エラーに変えない。
	_, err = re.Compile("/[a!!&&b]/v")
	var unsupported *re.UnsupportedVSetError
	if !errors.As(err, &unsupported) {
		t.Errorf("set operation error changed: %v", err)
	}
}
