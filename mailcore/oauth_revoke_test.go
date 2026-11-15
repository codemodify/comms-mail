package mailcore

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	oauth2 "goframework.io/auth-oauth2"
)

// countingTransport fails every request, counting them.
type countingTransport struct{ calls atomic.Int32 }

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	return nil, http.ErrHandlerTimeout
}

// comms-mail never revokes a grant: its providers name no revocation
// endpoint (a real Google one was left in oauthServer until 2026-11-15),
// a Revoke through its configuration makes no request, and no code of
// mailcore calls Revoke.
func TestOAuthNeverRevokes(t *testing.T) {
	for _, provider := range []string{"google", "microsoft"} {
		if ep := oauthServer(provider).RevocationEndpoint; ep != "" {
			t.Errorf("%s: a revocation endpoint, %s", provider, ep)
		}
		transport := &countingTransport{}
		cfg := oauthConfig(OAuthRequest{Provider: provider, ClientID: "cid"})
		cfg.HTTP = &http.Client{Transport: transport}
		err := cfg.Revoke(context.Background(), &oauth2.Token{AccessToken: "a", RefreshToken: "r"})
		if err == nil || transport.calls.Load() != 0 {
			t.Errorf("%s: Revoke made %d request(s), error %v", provider, transport.calls.Load(), err)
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Revoke" {
				t.Errorf("%s: a call to Revoke", fset.Position(sel.Pos()))
			}
			return true
		})
	}
}
