package gogen

import (
	"slices"
	"testing"
)

func TestDefaultPlugins(t *testing.T) {
	want := []string{"nodelib", "csvlib", "mathlib", "tomllib", "inilib", "sqlitelib", "officelib", "pdflib", "imagelib", "maillib"}
	got := DefaultPlugins()
	if !slices.Equal(got, want) {
		t.Fatalf("DefaultPlugins() = %v, want %v", got, want)
	}
	if _, err := BuildRegistry(got); err != nil {
		t.Fatal(err)
	}
	got[0] = "changed"
	if !slices.Equal(DefaultPlugins(), want) {
		t.Fatal("DefaultPlugins の返したスライスが共有されている")
	}
}
