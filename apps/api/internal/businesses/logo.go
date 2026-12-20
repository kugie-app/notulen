package businesses

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // decoders for logo checks
	_ "image/png"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/imports"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxLogo is the largest logo accepted. It shows about 10 mm tall on a
// PDF and 32 px on the web, so a small PNG is plenty.
const MaxLogo = 1 << 20

// SetLogo checks that data is a PNG or JPEG image, stores it and makes it
// the business's logo, deleting the previous one. It returns the new key.
func SetLogo(ctx context.Context, d *app.Deps, data []byte) (string, error) {
	if d.Files == nil {
		return "", httpjson.NewError(http.StatusServiceUnavailable, "storage_unavailable", "file storage is not configured")
	}
	if len(data) == 0 {
		return "", httpjson.Invalid(map[string]string{"file": "required"})
	}
	if len(data) > MaxLogo {
		return "", httpjson.Invalid(map[string]string{"file": "too_large"})
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return "", httpjson.Invalid(map[string]string{"file": "not_png_or_jpeg"})
	}
	if cfg.Width < 16 || cfg.Height < 16 || cfg.Width > 4000 || cfg.Height > 4000 {
		return "", httpjson.Invalid(map[string]string{"file": "bad_dimensions"})
	}
	// Decode it fully too: a valid header on a broken file would break PDFs.
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return "", httpjson.Invalid(map[string]string{"file": "not_png_or_jpeg"})
	}
	b := tenancy.From(ctx)
	ext, ct := ".png", "image/png"
	if format == "jpeg" {
		ext, ct = ".jpg", "image/jpeg"
	}
	key := fmt.Sprintf("b/%s/logo/%s%s", b.ID, uuid.NewString(), ext)
	if _, err := d.Files.Put(ctx, key, bytes.NewReader(data), int64(len(data)), ct); err != nil {
		return "", err
	}
	old, err := replaceLogo(ctx, d, key)
	if err != nil {
		_ = d.Files.Delete(context.WithoutCancel(ctx), key)
		return "", err
	}
	if old != "" {
		_ = d.Files.Delete(context.WithoutCancel(ctx), old)
	}
	return key, nil
}

// replaceLogo sets logo_key (empty removes it) and returns the old key.
func replaceLogo(ctx context.Context, d *app.Deps, key string) (string, error) {
	b := tenancy.From(ctx)
	var old string
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT logo_key FROM businesses WHERE id = $1 FOR UPDATE`, b.ID).Scan(&old); err != nil {
			return err
		}
		if err := sqlc.New(tx).SetBusinessLogo(ctx, sqlc.SetBusinessLogoParams{ID: b.ID, LogoKey: key}); err != nil {
			return err
		}
		action, summary := "update", "logo"
		if key == "" {
			action, summary = "delete", "logo removed"
		}
		return audit.Record(ctx, tx, audit.Entry{Action: action, Entity: "business", EntityID: b.ID, Summary: summary})
	})
	return old, err
}

// LogoURL is a short-lived link to the logo, or "".
func LogoURL(ctx context.Context, d *app.Deps, key string) string {
	if key == "" || d.Files == nil {
		return ""
	}
	u, err := d.Files.PresignGet(ctx, key, "", time.Hour)
	if err != nil {
		return ""
	}
	return u
}

func (h *handlers) putLogo(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxLogo+64<<10)
	file, _, err := r.FormFile("file")
	if err != nil {
		return httpjson.Invalid(map[string]string{"file": "too_large_or_missing"})
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxLogo+1))
	if err != nil {
		return err
	}
	if _, err := SetLogo(r.Context(), h.d, data); err != nil {
		return err
	}
	return h.get(w, r)
}

func (h *handlers) deleteLogo(w http.ResponseWriter, r *http.Request) error {
	old, err := replaceLogo(r.Context(), h.d, "")
	if err != nil {
		return err
	}
	if old != "" && h.d.Files != nil {
		_ = h.d.Files.Delete(context.WithoutCancel(r.Context()), old)
	}
	return h.get(w, r)
}

// ---- MCP ----

func init() {
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "update_business", Module: tenancy.ModSettings, Action: tenancy.Edit, Write: true, Free: true,
		Description: "Change the business profile: name, legal name, NPWP (15 or 16 digits; NITKU defaults to NPWP + 000000), PKP status and date, address, city, phone, email, fiscal year start month and document language (id or en). Only the fields given change. Works on every plan."}, mcpUpdateBusiness))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "set_business_logo", Module: tenancy.ModSettings, Action: tenancy.Edit, Write: true, Free: true,
		Description: "Set the business logo shown on invoices, PDFs and the public invoice page: a PNG or JPEG (at most 1 MB, 16 to 4000 px a side) as base64. Set remove true to take the logo off. Works on every plan."}, mcpSetLogo))
}

type mcpBusinessIn struct {
	Name            *string `json:"name,omitempty" jsonschema:"Trading name"`
	LegalName       *string `json:"legal_name,omitempty" jsonschema:"Registered name, e.g. PT Kugie Teknologi Indonesia"`
	NPWP            *string `json:"npwp,omitempty" jsonschema:"NPWP, 15 or 16 digits; punctuation is ignored"`
	NITKU           *string `json:"nitku,omitempty" jsonschema:"NITKU, 22 digits; default NPWP + 000000"`
	IsPKP           *bool   `json:"is_pkp,omitempty" jsonschema:"True when registered for VAT (PKP)"`
	PKPSince        *string `json:"pkp_since,omitempty" jsonschema:"PKP date YYYY-MM-DD; empty string clears it"`
	Address         *string `json:"address,omitempty"`
	City            *string `json:"city,omitempty"`
	Phone           *string `json:"phone,omitempty"`
	Email           *string `json:"email,omitempty"`
	FiscalYearStart *int    `json:"fiscal_year_start,omitempty" jsonschema:"Month the fiscal year starts, 1 to 12"`
	Locale          *string `json:"locale,omitempty" jsonschema:"Language of documents and emails: id or en"`
}

func mcpUpdateBusiness(ctx context.Context, d *app.Deps, in mcpBusinessIn) (map[string]any, error) {
	b := tenancy.From(ctx)
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		biz, err := sqlc.New(tx).GetBusiness(ctx, b.ID)
		if err != nil {
			return err
		}
		p := ProfileOf(biz)
		for _, f := range []struct {
			v  *string
			to *string
		}{{in.Name, &p.Name}, {in.LegalName, &p.LegalName}, {in.NPWP, &p.NPWP}, {in.NITKU, &p.NITKU}, {in.Address, &p.Address},
			{in.City, &p.City}, {in.Phone, &p.Phone}, {in.Email, &p.Email}, {in.Locale, &p.Locale}} {
			if f.v != nil {
				*f.to = *f.v
			}
		}
		if in.NPWP != nil && in.NITKU == nil {
			p.NITKU = "" // follows the new NPWP
		}
		if in.IsPKP != nil {
			p.IsPKP = *in.IsPKP
		}
		if in.FiscalYearStart != nil {
			p.FiscalYearStart = int16(*in.FiscalYearStart)
			if *in.FiscalYearStart < 1 || *in.FiscalYearStart > 12 {
				return httpjson.Invalid(map[string]string{"fiscal_year_start": "invalid_month"})
			}
		}
		if in.PKPSince != nil {
			p.PKPSince = datex.Date{}
			if *in.PKPSince != "" {
				if err := json.Unmarshal([]byte(`"`+*in.PKPSince+`"`), &p.PKPSince); err != nil {
					return httpjson.Invalid(map[string]string{"pkp_since": "invalid_date"})
				}
			}
		}
		return UpdateProfile(ctx, tx, p)
	})
	if err != nil {
		return nil, err
	}
	biz, err := sqlc.New(d.Pool).GetBusiness(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"name": biz.Name, "legal_name": biz.LegalName, "npwp": biz.Npwp, "nitku": biz.Nitku, "is_pkp": biz.IsPkp,
		"pkp_since": biz.PkpSince, "address": biz.Address, "city": biz.City, "phone": biz.Phone, "email": biz.Email,
		"fiscal_year_start": biz.FiscalYearStart, "locale": biz.Locale, "has_logo": biz.LogoKey != ""}, nil
}

type mcpLogoIn struct {
	ContentBase64 string `json:"content_base64,omitempty" jsonschema:"The image file, base64 (a data: URL is fine)"`
	Remove        bool   `json:"remove,omitempty" jsonschema:"True removes the logo"`
}

func mcpSetLogo(ctx context.Context, d *app.Deps, in mcpLogoIn) (map[string]any, error) {
	if in.Remove {
		old, err := replaceLogo(ctx, d, "")
		if err != nil {
			return nil, err
		}
		if old != "" && d.Files != nil {
			_ = d.Files.Delete(context.WithoutCancel(ctx), old)
		}
		return map[string]any{"has_logo": false}, nil
	}
	data, err := imports.DecodeBase64(in.ContentBase64, MaxLogo)
	if err != nil {
		return nil, httpjson.Prefix(err, "")
	}
	if _, err := SetLogo(ctx, d, data); err != nil {
		return nil, err
	}
	return map[string]any{"has_logo": true}, nil
}
