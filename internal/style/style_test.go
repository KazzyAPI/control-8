// Package style checks the coding rules of CLAUDE.md that go vet and gofmt do not know.
package style

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// D-175: a comment is a doc comment. It stands above a declaration or a field, never inside a function or behind a line of code.
// Directives such as go:embed are not comments. web/src/style.test.ts checks the same for the UI.
func TestD175_CommentsAreDocComments(t *testing.T) {
	skip := []string{"node_modules", "tmp", "dist", "bin"}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (slices.Contains(skip, d.Name()) || len(d.Name()) > 2 && d.Name()[0] == '.'):
			return filepath.SkipDir
		case d.IsDir() || filepath.Ext(path) != ".go":
			return nil
		}
		files := token.NewFileSet()
		f, err := parser.ParseFile(files, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		docs := docsOf(f)
		for _, c := range f.Comments {
			if !docs[c] && !strings.HasPrefix(c.List[0].Text, "//go:") {
				t.Errorf("%s: %q is not a doc comment", files.Position(c.Pos()), c.List[0].Text)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func docsOf(f *ast.File) map[*ast.CommentGroup]bool {
	docs := map[*ast.CommentGroup]bool{f.Doc: true}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			docs[x.Doc] = true
		case *ast.GenDecl:
			docs[x.Doc] = true
		case *ast.TypeSpec:
			docs[x.Doc] = true
		case *ast.ValueSpec:
			docs[x.Doc] = true
		case *ast.Field:
			docs[x.Doc] = true
		}
		return true
	})
	return docs
}
