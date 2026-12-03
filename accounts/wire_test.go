package accounts_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

// wireCodes are the values of the Code* consts of a wire.go, which the UI generates its types from.
func wireCodes(t *testing.T, path string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
			for _, s := range g.Specs {
				v := s.(*ast.ValueSpec)
				if strings.HasPrefix(v.Names[0].Name, "Code") {
					c, _ := strconv.Unquote(v.Values[0].(*ast.BasicLit).Value)
					codes = append(codes, c)
				}
			}
		}
	}
	return codes
}

// The UI's catalog test checks a translation for each code the wire.go files declare: every code must be there.
func TestWireCodesAreCodes(t *testing.T) {
	for path, codes := range map[string][]string{"wire.go": accounts.Codes, "accountshttp/wire.go": accountshttp.Codes} {
		got, want := wireCodes(t, path), slices.Clone(codes)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s codes %v, Codes %v", path, got, want)
		}
	}
}
