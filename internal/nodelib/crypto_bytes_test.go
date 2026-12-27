package nodelib

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

func TestHashValueBytesInput(t *testing.T) {
	// 「hello world」のバイト列でも新形式が動く
	var items []value.Value
	for _, b := range []byte("hello world") {
		items = append(items, value.Number(float64(b)))
	}
	data := value.ArrayValue(value.NewArray(items...))
	v, err := callCmd(t, "ハッシュ値計算", data, value.String("sha256"), value.String("base64"))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := v.String(); s != "uU0nuZNNPgilLlLX2n2r+sSE7+N6U4DukIj3rOLvzek=" {
		t.Errorf("base64 = %q", s)
	}
	// ALG・ENCとも未定義なら sha256 の hex
	v, err = callCmd(t, "ハッシュ値計算", data)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := v.String(); s != "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9" {
		t.Errorf("hex = %q", s)
	}
}
