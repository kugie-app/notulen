package businesses_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/storage"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func pngOf(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, x%h, color.RGBA{200, 240, 60, 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestLogoAndProfile(t *testing.T) {
	conn, err := net.DialTimeout("tcp", "localhost:9010", 300*time.Millisecond)
	if err != nil {
		t.Skip("local S3 not reachable on :9010")
	}
	conn.Close()
	c := apitest.New(t)
	files, err := storage.New(context.Background(), storage.Config{Endpoint: "localhost:9010", AccessKey: "notulen", SecretKey: "notulen-secret", Bucket: "notulen-backup-test", Region: "us-east-1"})
	if err != nil {
		t.Skipf("local S3: %v", err)
	}
	c.Deps.Files = files

	type profile struct {
		LogoKey string `json:"logo_key"`
		LogoURL string `json:"logo_url"`
		Name    string
		Npwp    string
		Nitku   string
		City    string
	}
	status, body := c.Upload(c.B("/logo"), "file", "logo.png", pngOf(64, 32), nil)
	var p profile
	_ = json.Unmarshal(body, &p)
	if status != http.StatusOK || p.LogoURL == "" || p.LogoKey == "" {
		t.Fatalf("upload %d %s", status, body)
	}
	first := p.LogoKey
	if st, b := c.Upload(c.B("/logo"), "file", "logo.txt", []byte("not an image at all"), nil); st != http.StatusUnprocessableEntity {
		t.Fatalf("text accepted: %d %s", st, b)
	}
	if st, _ := c.Upload(c.B("/logo"), "file", "big.png", make([]byte, 2<<20), nil); st == http.StatusOK {
		t.Fatal("2 MB accepted")
	}
	c.Upload(c.B("/logo"), "file", "logo2.png", pngOf(40, 40), nil)
	c.Do("GET", c.B("/"), nil, &p)
	if p.LogoKey == first || p.LogoKey == "" {
		t.Fatalf("replace: %s", p.LogoKey)
	}
	if _, err := files.Get(context.Background(), first); err == nil {
		t.Fatal("old logo left in storage")
	}

	// MCP: update the profile partly, and remove then set the logo.
	var owner uuid.UUID
	if err := c.Deps.Pool.QueryRow(context.Background(), `SELECT user_id FROM memberships WHERE business_id = $1 LIMIT 1`, c.BusinessID).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	biz, err := tenancy.Load(context.Background(), c.Deps.Pool, c.BusinessID, owner)
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenancy.With(context.Background(), biz)
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	call := func(name string, args any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(args)
		out, err := tools[name].Call(ctx, c.Deps, raw)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out.(map[string]any)
	}
	before := p.Name
	out := call("update_business", map[string]any{"city": "Bandung", "npwp": "01.234.567.8-901.000"})
	if out["city"] != "Bandung" || out["name"] != before || out["nitku"] != "0012345678901000000000" {
		t.Fatalf("update_business %v", out)
	}
	if !tools["update_business"].Free || !tools["set_business_logo"].Free {
		t.Fatal("profile tools must work on Free")
	}
	if out := call("set_business_logo", map[string]any{"remove": true}); out["has_logo"] != false {
		t.Fatal("remove")
	}
	call("set_business_logo", map[string]any{"content_base64": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(32, 32))})
	c.Do("GET", c.B("/"), nil, &p)
	if p.LogoKey == "" || p.City != "Bandung" {
		t.Fatalf("after mcp %+v", p)
	}
}
