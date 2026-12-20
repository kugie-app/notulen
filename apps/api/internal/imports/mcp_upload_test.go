package imports_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/imports"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

func TestMCPUploadPreviewCommitUndo(t *testing.T) {
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	d := &app.Deps{Pool: pool}
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	call := func(name string, args any) (any, error) {
		t.Helper()
		tool, ok := tools[name]
		if !ok {
			t.Fatalf("tool %s missing", name)
		}
		raw, _ := json.Marshal(args)
		return tool.Call(ctx, d, raw)
	}
	must := func(name string, args any) any {
		t.Helper()
		out, err := call(name, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	fieldErr := func(err error, want string) {
		t.Helper()
		var he *httpjson.Error
		if !errors.As(err, &he) || he.Fields["file"] != want {
			t.Fatalf("want file=%s, got %v", want, err)
		}
	}
	contacts := func() int {
		var n int
		_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM contacts WHERE business_id = $1 AND name LIKE 'Toko Contoh MCP%'`, b.ID).Scan(&n)
		return n
	}

	presets := must("list_import_presets", nil).(map[string]any)
	if ps := presets["presets"].([]imports.PresetInfo); len(ps) != len(imports.Presets) {
		t.Fatalf("presets %d", len(ps))
	}
	if !strings.Contains(tools["upload_import"].Description, "preset_c") {
		t.Fatalf("upload_import description lists no presets: %s", tools["upload_import"].Description)
	}

	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	imp := must("upload_import", map[string]any{"preset": "preset_c", "files": []map[string]any{
		{"name": "Contacts.csv", "content_base64": enc("Display Name,Contact Type\nToko Contoh MCP Satu,customer\n")},
	}}).(imports.Import)
	if imp.Status != "uploaded" || imp.Preset != "preset_c" {
		t.Fatalf("upload %+v", imp)
	}
	// A second file, URL-safe and unpadded.
	imp = must("add_import_file", map[string]any{"import_id": imp.ID, "file": map[string]any{
		"name": "Contacts2.csv", "content_base64": base64.RawURLEncoding.EncodeToString([]byte("Display Name,Contact Type\nToko Contoh MCP Dua,vendor\n")),
	}}).(imports.Import)
	if len(imp.Files) != 2 {
		t.Fatalf("files %v", imp.Files)
	}

	prev := must("preview_import", map[string]any{"id": imp.ID}).(imports.Preview)
	if c := prev.Summary.Entities["contact"]; prev.Summary.Errors != 0 || c.Created != 2 {
		t.Fatalf("preview %+v", prev.Summary)
	}
	if contacts() != 0 {
		t.Fatal("preview created contacts")
	}
	res := must("commit_import", map[string]any{"id": imp.ID.String()}).(map[string]any)
	imp = res["import"].(imports.Import)
	if imp.Status != "committed" || contacts() != 2 || res["next"] != nil || imp.Summary.Entities["contact"].Created != 2 {
		t.Fatalf("commit %s (%s), contacts %d", imp.Status, imp.Error, contacts())
	}
	imp = must("undo_import", map[string]any{"id": imp.ID}).(imports.Import)
	if imp.Status != "undone" || contacts() != 0 {
		t.Fatalf("undo %s, contacts %d", imp.Status, contacts())
	}

	// Foreign vendors from the country column, with no NPWP.
	imp = must("upload_import", map[string]any{"preset": "preset_c", "files": []map[string]any{
		{"name": "Vendors.csv", "content_base64": enc("Display Name,Contact Type,Billing Country\nAWS MCP,vendor,United States\nLokal MCP,vendor,Indonesia\nAntah MCP,vendor,Atlantis\n")},
	}}).(imports.Import)
	imp = must("commit_import", map[string]any{"id": imp.ID}).(map[string]any)["import"].(imports.Import)
	if imp.Status != "committed" {
		t.Fatalf("vendors %s %s", imp.Status, imp.Error)
	}
	for name, want := range map[string]string{"AWS MCP": "true USA OTHER", "Lokal MCP": "false IDN NPWP", "Antah MCP": "true  OTHER"} {
		var foreign bool
		var country, idType string
		if err := pool.QueryRow(context.Background(), `SELECT is_foreign, country_code, tax_id_type FROM contacts WHERE business_id = $1 AND name = $2`, b.ID, name).Scan(&foreign, &country, &idType); err != nil {
			t.Fatal(name, err)
		}
		if got := fmt.Sprintf("%v %s %s", foreign, country, idType); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}

	// Bad input.
	_, err := call("upload_import", map[string]any{"files": []map[string]any{{"name": "a.csv", "content_base64": "%%%not-base64%%%"}}})
	fieldErr(err, "invalid_base64")
	big := base64.StdEncoding.EncodeToString(make([]byte, imports.MaxMCPUpload+1))
	_, err = call("upload_import", map[string]any{"files": []map[string]any{{"name": "a.csv", "content_base64": big}}})
	fieldErr(err, "too_large")
	_, err = call("upload_import", map[string]any{"files": []map[string]any{}})
	fieldErr(err, "required")
	var he *httpjson.Error
	if _, err = call("upload_import", map[string]any{"preset": "nope", "files": []map[string]any{{"name": "a.csv", "content_base64": enc("A,B\n1,2\n")}}}); !errors.As(err, &he) || he.Fields["preset"] != "unknown_preset" {
		t.Fatalf("unknown preset: %v", err)
	}
}
