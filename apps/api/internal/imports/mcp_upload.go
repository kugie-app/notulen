package imports

import (
	"context"
	"encoding/base64"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxMCPUpload caps one file an agent sends as base64 (decoded size).
const MaxMCPUpload = min(5<<20, MaxUpload)

// MCP tools that let an agent upload the files itself, so a whole import
// (upload, preview, commit, undo) can run without the web screen.
func registerUploadMCP() {
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "list_import_presets", Module: tenancy.ModImports, Action: tenancy.View,
		Description: "List the data import presets (id, label, description and the entities each creates, in order) and the generic field names per entity for manual mapping. Use a preset id with upload_import."},
		func(ctx context.Context, d *app.Deps, _ struct{}) (map[string]any, error) { return PresetList(), nil }))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "upload_import", Module: tenancy.ModImports, Action: tenancy.Create, Write: true,
		Description: "Start a data import from XLSX or CSV files sent as base64 (max 5 MB each). Presets: " + presetIDs() +
			" (see list_import_presets); leave preset empty to detect it from the column headers. Returns the import with its id and what each sheet was detected as; then run preview_import and commit_import. Needs Notulen Pro."},
		mcpUploadImport))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "add_import_file", Module: tenancy.ModImports, Action: tenancy.Create, Write: true,
		Description: "Add one more XLSX or CSV file (base64, max 5 MB) to an import that is not committed yet. Needs Notulen Pro."},
		mcpAddImportFile))
}

func presetIDs() string {
	ids := make([]string, 0, len(Presets))
	for _, p := range Presets {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, ", ")
}

// MCPFile is a file an agent sends inline.
type MCPFile struct {
	Name          string `json:"name" jsonschema:"File name with extension, e.g. contacts.csv or export.xlsx"`
	ContentBase64 string `json:"content_base64" jsonschema:"File content, base64 encoded (max 5 MB decoded)"`
}

type mcpUploadIn struct {
	Preset      string    `json:"preset,omitempty" jsonschema:"Preset id from list_import_presets; empty = detect from the headers"`
	Files       []MCPFile `json:"files" jsonschema:"One or more XLSX or CSV files"`
	OpeningDate string    `json:"opening_date,omitempty" jsonschema:"Cut-over date YYYY-MM-DD for opening balances without a date of their own"`
	From        string    `json:"from,omitempty" jsonschema:"Only documents dated on or after YYYY-MM-DD"`
	To          string    `json:"to,omitempty" jsonschema:"Only documents dated on or before YYYY-MM-DD"`
}

type mcpAddFileIn struct {
	ImportID uuid.UUID `json:"import_id" jsonschema:"Import id"`
	File     MCPFile   `json:"file"`
}

// DecodeBase64 decodes standard or URL-safe base64, padded or not, with or
// without a data: URL prefix and line breaks. The decoded size must not pass
// max: an oversized or unreadable file is a 422 on field "file".
func DecodeBase64(s string, max int) ([]byte, error) {
	if i := strings.Index(s, ";base64,"); i >= 0 && strings.HasPrefix(s, "data:") {
		s = s[i+len(";base64,"):]
	}
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return nil, httpjson.Invalid(map[string]string{"file": "required"})
	}
	raw := strings.TrimRight(s, "=")
	if base64.RawStdEncoding.DecodedLen(len(raw)) > max {
		return nil, httpjson.Invalid(map[string]string{"file": "too_large"})
	}
	enc := base64.RawStdEncoding
	if strings.ContainsAny(raw, "-_") {
		enc = base64.RawURLEncoding
	}
	data, err := enc.DecodeString(raw)
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{"file": "invalid_base64"})
	}
	return data, nil
}

func (f MCPFile) decode() (File, error) {
	name := path.Base(strings.TrimSpace(f.Name))
	if name == "" || name == "." || name == "/" {
		return File{}, httpjson.Invalid(map[string]string{"name": "required"})
	}
	data, err := DecodeBase64(f.ContentBase64, MaxMCPUpload)
	if err != nil {
		return File{}, err
	}
	return File{Name: name, Data: data}, nil
}

func mcpUploadImport(ctx context.Context, d *app.Deps, in mcpUploadIn) (Import, error) {
	if len(in.Files) == 0 {
		return Import{}, httpjson.Invalid(map[string]string{"file": "required"})
	}
	files := make([]File, 0, len(in.Files))
	for _, f := range in.Files {
		file, err := f.decode()
		if err != nil {
			return Import{}, err
		}
		files = append(files, file)
	}
	opts := Options{OpeningDate: in.OpeningDate, From: in.From, To: in.To}
	var imp Import
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		imp, err = Create(ctx, tx, strings.TrimSpace(in.Preset), files, opts)
		return err
	})
	return imp, err
}

func mcpAddImportFile(ctx context.Context, d *app.Deps, in mcpAddFileIn) (Import, error) {
	file, err := in.File.decode()
	if err != nil {
		return Import{}, err
	}
	var imp Import
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		imp, err = AddFile(ctx, tx, in.ImportID, file)
		return err
	})
	return imp, err
}
