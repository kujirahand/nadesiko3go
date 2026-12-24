package main

import "encoding/json"

// marshalJSON は値をJSON文字列にしてBindの戻り値として返す。
// 特権ブリッジの各ハンドラで繰り返していた Marshal の定型をまとめたもの。
// Marshal の失敗は従来どおり無視する（空文字列になる）。
func marshalJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// okResult は成否だけを返す操作（OSファイラー・ターミナル・外部ブラウザ）の応答。
type okResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// okResultJSON は err から okResult を作ってJSON文字列にする。
func okResultJSON(err error) string {
	res := okResult{}
	if err != nil {
		res.OK = false
		res.Error = err.Error()
	} else {
		res.OK = true
	}
	return marshalJSON(res)
}

// pathResult は作成したパスを返す操作（プロジェクトのメインファイル・新規フォルダ）の応答。
// 成功時だけ path を詰める。
type pathResult struct {
	OK    bool   `json:"ok"`
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

// pathResultJSON は path と err から pathResult を作ってJSON文字列にする。
func pathResultJSON(path string, err error) string {
	res := pathResult{}
	if err != nil {
		res.OK = false
		res.Error = err.Error()
	} else {
		res.OK = true
		res.Path = path
	}
	return marshalJSON(res)
}

// dialogResult はOSのファイル選択・保存ダイアログの応答。
// 選択されなかった（パスが空）ときは canceled を立てる。
type dialogResult struct {
	OK       bool   `json:"ok"`
	Path     string `json:"path,omitempty"`
	Canceled bool   `json:"canceled,omitempty"`
	Error    string `json:"error,omitempty"`
}

// dialogResultJSON は path と err から dialogResult を作ってJSON文字列にする。
func dialogResultJSON(path string, err error) string {
	res := dialogResult{}
	if err != nil {
		res.OK = false
		res.Error = err.Error()
	} else if path == "" {
		res.OK = true
		res.Canceled = true
	} else {
		res.OK = true
		res.Path = path
	}
	return marshalJSON(res)
}

// saveFileResult はファイル保存の応答。pathResult と違い、
// path は成否にかかわらず常に出力する（omitemptyを付けない）。
type saveFileResult struct {
	OK    bool   `json:"ok"`
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
}

// saveFileResultJSON は path と err から saveFileResult を作ってJSON文字列にする。
func saveFileResultJSON(path string, err error) string {
	res := saveFileResult{
		Path: path,
	}
	if err != nil {
		res.OK = false
		res.Error = err.Error()
	} else {
		res.OK = true
	}
	return marshalJSON(res)
}

// aiProjectResult はAI開発用プロジェクト作成の応答。
// エラー時も作成先のパスとファイル名一覧を詰める。
type aiProjectResult struct {
	OK    bool     `json:"ok"`
	Path  string   `json:"path,omitempty"`
	Files []string `json:"files,omitempty"`
	Error string   `json:"error,omitempty"`
}

// aiProjectResultJSON は作成結果から aiProjectResult を作ってJSON文字列にする。
func aiProjectResultJSON(path string, files []string, err error) string {
	res := aiProjectResult{
		Path:  path,
		Files: files,
	}
	if err != nil {
		res.Error = err.Error()
	} else {
		res.OK = true
	}
	return marshalJSON(res)
}
