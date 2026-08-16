package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var directive = regexp.MustCompile(`^//[a-z0-9]+:[a-z0-9]`)

func keep(text string) bool {
	return directive.MatchString(text)
}

func source(filename string, src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}

	type span struct{ start, end int }
	var cuts []span
	for _, group := range file.Comments {
		for _, c := range group.List {
			if keep(c.Text) {
				continue
			}
			start := fset.Position(c.Pos()).Offset
			end := fset.Position(c.End()).Offset
			cuts = append(cuts, span{start, end})
		}
	}
	if len(cuts) == 0 {
		return format.Source(src)
	}

	var out bytes.Buffer
	prev := 0
	for _, cut := range cuts {
		start, end := cut.start, cut.end
		lineStart := bytes.LastIndexByte(src[:start], '\n') + 1
		blankBefore := strings.TrimSpace(string(src[lineStart:start])) == ""
		if blankBefore && start > prev && lineStart >= prev {
			start = lineStart
		}
		lineEnd := bytes.IndexByte(src[end:], '\n')
		if lineEnd < 0 {
			lineEnd = len(src)
		} else {
			lineEnd += end
		}
		blankAfter := strings.TrimSpace(string(src[end:lineEnd])) == ""
		if blankBefore && blankAfter && lineEnd < len(src) {
			end = lineEnd + 1
		}
		if start < prev {
			start = prev
		}
		out.Write(src[prev:start])
		prev = end
	}
	out.Write(src[prev:])

	return format.Source(out.Bytes())
}

func rewriteFile(path string) (bool, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	out, err := source(path, src)
	if err != nil {
		return false, err
	}
	if bytes.Equal(src, out) {
		return false, nil
	}
	return true, os.WriteFile(path, out, 0o644)
}

func rewriteDir(root string) ([]string, error) {
	var changed []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		did, err := rewriteFile(path)
		if err != nil {
			return err
		}
		if did {
			changed = append(changed, path)
		}
		return nil
	})
	return changed, err
}

func main() {
	flag.Parse()
	roots := flag.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, root := range roots {
		changed, err := rewriteDir(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "decomment:", err)
			os.Exit(1)
		}
		for _, path := range changed {
			fmt.Println(path)
		}
	}
}
