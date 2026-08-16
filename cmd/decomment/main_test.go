package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceRemovesComments(t *testing.T) {
	src := `package p

// Doc comment.
func F() int {
	x := 1 // trailing
	/* block */
	return x
}
`
	want := `package p

func F() int {
	x := 1
	return x
}
`
	got, err := source("p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSourceKeepsDirectives(t *testing.T) {
	src := `//go:build linux

package p

import _ "embed"

//go:embed p.go
var self string

// plain comment
var n = 1
`
	got, err := source("p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out := string(got)
	for _, want := range []string{"//go:build linux", "//go:embed p.go"} {
		if !strings.Contains(out, want) {
			t.Errorf("directive %q was removed:\n%s", want, out)
		}
	}
	if strings.Contains(out, "plain comment") {
		t.Errorf("plain comment survived:\n%s", out)
	}
}

func TestSourceRejectsBrokenFile(t *testing.T) {
	if _, err := source("p.go", []byte("package")); err == nil {
		t.Error("want a parse error")
	}
}

func TestRewriteDirRewritesFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	if err := os.WriteFile(path, []byte("package p\n\n// gone\nvar A = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skipped := filepath.Join(dir, "testdata")
	if err := os.MkdirAll(skipped, 0o755); err != nil {
		t.Fatal(err)
	}
	keptPath := filepath.Join(skipped, "b.go")
	kept := []byte("package p\n\n// stays\nvar B = 1\n")
	if err := os.WriteFile(keptPath, kept, 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := rewriteDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || changed[0] != path {
		t.Fatalf("changed = %v, want %v", changed, []string{path})
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "package p\n\nvar A = 1\n" {
		t.Errorf("got:\n%s", got)
	}

	still, err := os.ReadFile(keptPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(still) != string(kept) {
		t.Errorf("testdata was rewritten:\n%s", still)
	}
}

func TestRewriteFileIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	if err := os.WriteFile(path, []byte("package p\n\n// gone\nvar A = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := rewriteFile(path); err != nil || !changed {
		t.Fatalf("first pass: changed=%v err=%v", changed, err)
	}
	if changed, err := rewriteFile(path); err != nil || changed {
		t.Fatalf("second pass: changed=%v err=%v", changed, err)
	}
}
