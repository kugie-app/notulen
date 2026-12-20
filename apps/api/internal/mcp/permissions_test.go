package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
)

// Every registered tool must belong to a permission, and a tool's write flag
// must match its permission's, or a "read" tick could unlock a write.
func TestEveryToolHasAPermission(t *testing.T) {
	write, free := map[string]bool{}, map[string]bool{}
	for _, p := range Permissions {
		write[p.Key] = p.Write
		free[p.Key] = p.Free
	}
	for _, tl := range app.MCPTools() {
		if tl.Name == alwaysAllowed {
			if tl.Write {
				t.Fatalf("%s is always allowed but writes", tl.Name)
			}
			continue
		}
		p, ok := toolPermission[tl.Name]
		if !ok {
			t.Errorf("tool %s has no permission in toolPermission", tl.Name)
			continue
		}
		if free[p] != tl.Free {
			t.Errorf("tool %s (free=%v) is under %s (free=%v)", tl.Name, tl.Free, p, free[p])
		}
		if write[p] != tl.Write {
			t.Errorf("tool %s (write=%v) is under %s (write=%v)", tl.Name, tl.Write, p, write[p])
		}
	}
}

func TestPermitted(t *testing.T) {
	if !permitted(nil, "create_journal") || !permitted([]string{"read_books"}, "get_business") {
		t.Fatal("nil permissions or get_business refused")
	}
	if permitted([]string{"read_books"}, "create_journal") || permitted([]string{"read_books"}, "list_invoices") || permitted(nil, "no_such_tool") {
		t.Fatal("ungranted tool allowed")
	}
}

func TestClientBrand(t *testing.T) {
	for _, tc := range []struct {
		uris []string
		want string
	}{
		{[]string{"https://claude.ai/api/mcp/auth_callback"}, "claude"},
		{[]string{"https://claude.ai/api/mcp/auth_callback", "https://claude.com/api/mcp/auth_callback"}, "claude"},
		{[]string{"https://chatgpt.com/connector_platform_oauth_redirect"}, "chatgpt"},
		{[]string{"https://grok.com/oauth/callback"}, "grok"},
		{[]string{"https://acme.app.n8n.cloud/rest/oauth2-credential/callback"}, "n8n"},
		{[]string{"http://claude.ai/callback"}, ""},                                        // not https
		{[]string{"https://claude.ai.evil.example/cb"}, ""},                                // lookalike
		{[]string{"https://evilclaude.ai/cb"}, ""},                                         // not a subdomain
		{[]string{"https://claude.ai/cb", "https://evil.example/cb"}, ""},                  // mixed
		{[]string{"https://claude.ai/cb", "https://chatgpt.com/cb"}, ""},                   // two brands
		{[]string{"http://127.0.0.1:4567/callback"}, ""},                                   // local app
		{[]string{"https://n8n.internal.example.com/rest/oauth2-credential/callback"}, ""}, // self-hosted
	} {
		if got := clientBrand(tc.uris); got != tc.want {
			t.Errorf("clientBrand(%v) = %q, want %q", tc.uris, got, tc.want)
		}
	}
}

// Arguments decode with encoding/json, so a schema must describe the JSON
// form: no property may be the [16]byte array a uuid.UUID infers to.
func TestToolSchemasUseJSONShapes(t *testing.T) {
	for _, tl := range app.MCPTools() {
		b, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatalf("%s: %v", tl.Name, err)
		}
		if strings.Contains(string(b), `"maxItems":16`) || strings.Contains(string(b), `"minItems":16`) {
			t.Errorf("%s declares a 16-item array (a uuid as bytes): %s", tl.Name, b)
		}
	}
}
