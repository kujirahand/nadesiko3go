package cliutil

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/doctest"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

func TestBuildBundleListPolicy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "test.nako3")
	if err := os.WriteFile(src, []byte("1を表示\n"), 0644); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "packed")
	var stdout, stderr bytes.Buffer
	if err := BuildBundle([]string{src, "--runtime", self, "--out", out}, &stdout, &stderr, vm.CompileProgram, BundleOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, strict := range []bool{false, true} {
		stdout.Reset()
		err := BuildBundle([]string{out, "--list", "extra"}, &stdout, &stderr, vm.CompileProgram, BundleOptions{StrictList: strict})
		if strict {
			if err == nil || !strings.Contains(err.Error(), "余分な引数") {
				t.Fatalf("strict list: %v", err)
			}
		} else if err != nil || !strings.Contains(stdout.String(), "プログラム:") {
			t.Fatalf("CUI list: %v; %q", err, stdout.String())
		}
	}
}

func TestRunDocTestsOptions(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(src, []byte("{{{#nako3\n1を表示。\n### 表示結果: 2\n}}}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"gonako-doctest", "gonako-gui-doctest"} {
		var stdout, stderr bytes.Buffer
		opts := DocTestOptions{DefaultTargets: []string{src}, Usage: "custom usage", Tool: tool}
		if err := RunDocTests([]string{"--usage"}, &stdout, &stderr, opts); err != nil || stdout.String() != "custom usage" {
			t.Fatalf("usage: %v %q", err, stdout.String())
		}
		stdout.Reset()
		if err := RunDocTests([]string{"--json"}, &stdout, &stderr, opts); err == nil {
			t.Fatal("mismatch should fail")
		}
		var r doctest.JSONReport
		if err := json.Unmarshal(stdout.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if r.Tool != tool || r.Failed != 1 || r.Count != 1 {
			t.Fatalf("report=%+v", r)
		}
	}
}
