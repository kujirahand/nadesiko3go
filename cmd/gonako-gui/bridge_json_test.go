package main

import (
	"encoding/json"
	"errors"
	"testing"
)

// marshalJSON は encoding/json の Marshal と同じ文字列を返すこと。
func TestMarshalJSONMatchesEncodingJSON(t *testing.T) {
	type sample struct {
		Name  string   `json:"name"`
		Count int      `json:"count,omitempty"`
		Tags  []string `json:"tags"`
	}
	for _, v := range []any{
		sample{Name: "なでしこ", Tags: []string{"a", "b"}},
		sample{},
		map[string]any{"ok": true, "path": "/tmp/a.nako3", "error": ""},
		map[string]string{"folder": "", "effective": "/home"},
	} {
		want, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if got := marshalJSON(v); got != string(want) {
			t.Fatalf("marshalJSON(%#v) = %s, want %s", v, got, want)
		}
	}
}

func TestOkResultJSON(t *testing.T) {
	if got := okResultJSON(nil); got != `{"ok":true}` {
		t.Fatalf("okResultJSON(nil) = %s", got)
	}
	if got := okResultJSON(errors.New("失敗")); got != `{"ok":false,"error":"失敗"}` {
		t.Fatalf("okResultJSON(err) = %s", got)
	}
}

func TestPathResultJSON(t *testing.T) {
	if got := pathResultJSON("/tmp/main.nako3", nil); got != `{"ok":true,"path":"/tmp/main.nako3"}` {
		t.Fatalf("pathResultJSON(成功) = %s", got)
	}
	// エラー時は path を渡しても出さない（従来どおり成功時だけ詰める）
	if got := pathResultJSON("/tmp/main.nako3", errors.New("作れません")); got != `{"ok":false,"error":"作れません"}` {
		t.Fatalf("pathResultJSON(エラー) = %s", got)
	}
	// path が空なら path キーを出さない
	if got := pathResultJSON("", nil); got != `{"ok":true}` {
		t.Fatalf("pathResultJSON(空のpath) = %s", got)
	}
}

func TestDialogResultJSON(t *testing.T) {
	if got := dialogResultJSON("/tmp/a.nako3", nil); got != `{"ok":true,"path":"/tmp/a.nako3"}` {
		t.Fatalf("dialogResultJSON(選択) = %s", got)
	}
	if got := dialogResultJSON("", nil); got != `{"ok":true,"canceled":true}` {
		t.Fatalf("dialogResultJSON(キャンセル) = %s", got)
	}
	if got := dialogResultJSON("", errors.New("開けません")); got != `{"ok":false,"error":"開けません"}` {
		t.Fatalf("dialogResultJSON(エラー) = %s", got)
	}
}

func TestSaveFileResultJSON(t *testing.T) {
	if got := saveFileResultJSON("/tmp/a.nako3", nil); got != `{"ok":true,"path":"/tmp/a.nako3"}` {
		t.Fatalf("saveFileResultJSON(成功) = %s", got)
	}
	// path は omitempty ではないので、空でも "path":"" が出る
	if got := saveFileResultJSON("", nil); got != `{"ok":true,"path":""}` {
		t.Fatalf("saveFileResultJSON(空のpath) = %s", got)
	}
	// エラー時も path を詰める
	if got := saveFileResultJSON("/tmp/a.nako3", errors.New("書けません")); got != `{"ok":false,"path":"/tmp/a.nako3","error":"書けません"}` {
		t.Fatalf("saveFileResultJSON(エラー) = %s", got)
	}
}

// createAIProject の応答は、エラー時も path と files を詰める。
func TestAIProjectResultJSON(t *testing.T) {
	if got := aiProjectResultJSON("/tmp/p", []string{"main.nako3"}, nil); got != `{"ok":true,"path":"/tmp/p","files":["main.nako3"]}` {
		t.Fatalf("aiProjectResultJSON(成功) = %s", got)
	}
	if got := aiProjectResultJSON("/tmp/p", []string{"main.nako3"}, errors.New("途中で失敗")); got != `{"ok":false,"path":"/tmp/p","files":["main.nako3"],"error":"途中で失敗"}` {
		t.Fatalf("aiProjectResultJSON(エラー) = %s", got)
	}
}
