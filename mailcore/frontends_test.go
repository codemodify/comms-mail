package mailcore

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The front ends reach the store only through the daemon's API, so none of
// them links SQLite: neither they nor any of the app's packages they import
// (mailcore among them) imports the driver, or internal/sqlite, which
// links it for the programs that own the store (the owner's decision D3,
// 2026-11-13). goframework's modules link no third-party code, so the
// app's own imports are the whole of it.
func TestFrontEndsLinkNoSQLite(t *testing.T) {
	const module = "github.com/codemodify/comms-mail/"
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, program := range []string{"cmd/comms-mail-gui", "cmd/comms-mail-tui", "cmd/comms-mail-wui"} {
		seen := map[string]bool{}
		var walk func(pkg string, via []string)
		walk = func(pkg string, via []string) {
			if seen[pkg] {
				return
			}
			seen[pkg] = true
			files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pkg), "*.go"))
			if err != nil || len(files) == 0 {
				t.Fatalf("%s: no Go files (%v)", pkg, err)
			}
			for _, f := range files {
				if strings.HasSuffix(f, "_test.go") {
					continue
				}
				file, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly|parser.ParseComments)
				if err != nil {
					t.Fatal(err)
				}
				if ignoreTagged(file.Comments) {
					continue
				}
				for _, imp := range file.Imports {
					path, _ := strconv.Unquote(imp.Path.Value)
					if strings.HasPrefix(path, "modernc.org/") || path == module+"internal/sqlite" {
						t.Errorf("%s links SQLite: %s imports %s (through %s)", program, rel(root, f), path, strings.Join(append(via, pkg), " > "))
					}
					if strings.HasPrefix(path, module) {
						walk(strings.TrimPrefix(path, module), append(via, pkg))
					}
				}
			}
		}
		walk(program, nil)
		if !seen["mailcore"] {
			t.Fatalf("%s does not import mailcore", program)
		}
	}
}

func ignoreTagged(groups []*ast.CommentGroup) bool {
	for _, g := range groups {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:build") && strings.Contains(c.Text, "ignore") {
				return true
			}
		}
	}
	return false
}

func rel(root, f string) string {
	r, err := filepath.Rel(root, f)
	if err != nil {
		return f
	}
	return r
}
