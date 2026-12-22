package contacts

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MCP tools for contacts (PRO-2017). Amounts are decimal strings.

func init() {
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "list_contacts", Module: tenancy.ModContacts, Action: tenancy.View,
		Description: "List contacts (customers, suppliers, employees) with their open receivable and payable. Filter by type and search text (name, company, code, tax id or email). Archived contacts are hidden unless include_archived is true."}, mcpListContacts))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "get_contact", Module: tenancy.ModContacts, Action: tenancy.View,
		Description: "Get one contact, by id or code, with all its fields and its AR/AP balance (receivable, payable, net)."}, mcpGetContact))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_contact", Module: tenancy.ModContacts, Action: tenancy.Create, Write: true,
		Description: "Create a contact. name is required and at least one of is_customer, is_supplier or is_employee must be true. The code is generated (C-0001, V-0001, E-0001) when omitted. For a contact outside Indonesia give country_code (e.g. USA): it is then foreign and needs no NPWP. NPWP numbers are normalised to 16 digits and the NITKU defaults to the NPWP followed by 000000. Needs Notulen Pro."}, mcpCreateContact))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_contacts", Module: tenancy.ModContacts, Action: tenancy.Create, Write: true,
		Description: "Create up to 200 contacts in one call, each with the same fields as create_contact. All or nothing: if any contact is invalid, none is created and the error names it (contacts.3.name). For bigger lists, upload a sheet with upload_import. Needs Notulen Pro."}, mcpCreateContacts))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "update_contact", Module: tenancy.ModContacts, Action: tenancy.Edit, Write: true,
		Description: "Change a contact by id or code. Only the fields given change; every other field keeps its value. Set is_archived true to archive a contact (hidden from lists, history kept) or false to restore it. Use new_code to rename the code. Changing tax_id_number without nitku resets the NITKU to its default. Needs Notulen Pro."}, mcpUpdateContact))
}

type mcpListContactsIn struct {
	Search          string `json:"search,omitempty" jsonschema:"Text to find in name, company, code, tax id number or email"`
	Type            string `json:"type,omitempty" jsonschema:"Only contacts of this type: customer, supplier or employee"`
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"Also list archived contacts"`
	Limit           int    `json:"limit,omitempty" jsonschema:"1 to 500, default 50"`
	Offset          int    `json:"offset,omitempty"`
}

// MCPContact is a contact as list_contacts shows it.
type MCPContact struct {
	ID             uuid.UUID  `json:"id"`
	Code           string     `json:"code"`
	Name           string     `json:"name"`
	Company        string     `json:"company,omitempty"`
	IsCustomer     bool       `json:"is_customer"`
	IsSupplier     bool       `json:"is_supplier"`
	IsEmployee     bool       `json:"is_employee"`
	Emails         []string   `json:"emails,omitempty"`
	Phones         []string   `json:"phones,omitempty"`
	TaxIDType      string     `json:"tax_id_type,omitempty"`
	TaxIDNumber    string     `json:"tax_id_number,omitempty"`
	IsArchived     bool       `json:"is_archived,omitempty"`
	Receivable     money.D    `json:"receivable"`
	Payable        money.D    `json:"payable"`
	LastActivityAt *time.Time `json:"last_activity_at,omitempty"`
}

func mcpListContacts(ctx context.Context, d *app.Deps, in mcpListContactsIn) (map[string]any, error) {
	if in.Limit <= 0 || in.Limit > 500 {
		in.Limit = 50
	}
	p := sqlc.ListContactsParams{BusinessID: tenancy.From(ctx).ID, IncludeArchived: in.IncludeArchived,
		Lim: int32(in.Limit), Off: int32(max(in.Offset, 0))}
	if v := strings.TrimSpace(in.Type); v != "" {
		switch v {
		case "customer", "supplier", "employee":
		default:
			return nil, httpjson.Invalid(map[string]string{"type": "invalid_contact_type"})
		}
		p.Kind = &v
	}
	if v := strings.TrimSpace(in.Search); v != "" {
		p.Search = &v
	}
	rows, err := List(ctx, d.Pool, p)
	if err != nil {
		return nil, err
	}
	out := make([]MCPContact, 0, len(rows))
	for _, r := range rows {
		out = append(out, MCPContact{ID: r.ID, Code: r.Code, Name: r.Name, Company: r.Company, IsCustomer: r.IsCustomer,
			IsSupplier: r.IsSupplier, IsEmployee: r.IsEmployee, Emails: r.Emails, Phones: r.Phones, TaxIDType: r.TaxIDType,
			TaxIDNumber: r.TaxIDNumber, IsArchived: r.IsArchived, Receivable: r.Receivable, Payable: r.Payable,
			LastActivityAt: r.LastActivityAt})
	}
	return map[string]any{"contacts": out}, nil
}

type mcpContactRef struct {
	ID   string `json:"id,omitempty" jsonschema:"Contact id; or give code"`
	Code string `json:"code,omitempty" jsonschema:"Contact code, e.g. C-0001"`
}

// resolve finds the business's contact by id or, failing that, by code.
func (r mcpContactRef) resolve(ctx context.Context, q dbx.Querier) (sqlc.Contact, error) {
	b := tenancy.From(ctx)
	id, err := uuid.Parse(strings.TrimSpace(r.ID))
	if err != nil {
		code := strings.TrimSpace(r.Code)
		if code == "" {
			return sqlc.Contact{}, httpjson.Invalid(map[string]string{"id": "required"})
		}
		if err := q.QueryRow(ctx, `SELECT id FROM contacts WHERE business_id = $1 AND code = $2`, b.ID, code).Scan(&id); err != nil {
			if dbx.IsNoRows(err) {
				return sqlc.Contact{}, httpjson.ErrNotFound
			}
			return sqlc.Contact{}, err
		}
	}
	return Get(ctx, q, b.ID, id)
}

func mcpGetContact(ctx context.Context, d *app.Deps, in mcpContactRef) (map[string]any, error) {
	c, err := in.resolve(ctx, d.Pool)
	if err != nil {
		return nil, err
	}
	bal, err := GetBalance(ctx, d.Pool, c.BusinessID, c.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"contact": c, "balance": bal}, nil
}

// mcpContactFields are the editable contact fields. A nil field is left as
// it is (update) or takes its default (create).
type mcpContactFields struct {
	Name                    *string   `json:"name,omitempty" jsonschema:"Contact name"`
	Company                 *string   `json:"company,omitempty" jsonschema:"Company name"`
	IsCustomer              *bool     `json:"is_customer,omitempty"`
	IsSupplier              *bool     `json:"is_supplier,omitempty"`
	IsEmployee              *bool     `json:"is_employee,omitempty"`
	IsForeign               *bool     `json:"is_foreign,omitempty" jsonschema:"True for a contact outside Indonesia (a foreign vendor such as a cloud provider). Implied by a country_code other than IDN. Foreign contacts need no NPWP: their tax id type defaults to OTHER"`
	Emails                  *[]string `json:"emails,omitempty" jsonschema:"Email addresses; replaces the whole list"`
	Phones                  *[]string `json:"phones,omitempty" jsonschema:"Phone numbers; replaces the whole list"`
	BillingAddress          *string   `json:"billing_address,omitempty"`
	BillingCity             *string   `json:"billing_city,omitempty"`
	BillingPostalCode       *string   `json:"billing_postal_code,omitempty"`
	ShippingAddress         *string   `json:"shipping_address,omitempty"`
	ShippingCity            *string   `json:"shipping_city,omitempty"`
	ShippingPostalCode      *string   `json:"shipping_postal_code,omitempty"`
	TaxIDType               *string   `json:"tax_id_type,omitempty" jsonschema:"NPWP, NIK, PASSPORT or OTHER; default NPWP (OTHER for foreign contacts)"`
	TaxIDNumber             *string   `json:"tax_id_number,omitempty" jsonschema:"NPWP (15 or 16 digits), NIK (16 digits) or other id"`
	TaxpayerName            *string   `json:"taxpayer_name,omitempty" jsonschema:"Name on the tax id; defaults to company, then name"`
	NITKU                   *string   `json:"nitku,omitempty" jsonschema:"22-digit NITKU; defaults to the NPWP/NIK followed by 000000"`
	NPPKP                   *string   `json:"nppkp,omitempty"`
	IsPKP                   *bool     `json:"is_pkp,omitempty" jsonschema:"True if the contact is a VAT-registered entrepreneur (PKP)"`
	CountryCode             *string   `json:"country_code,omitempty" jsonschema:"ISO 3166 alpha-3 country such as USA, SGP or IRL. Any value other than IDN marks the contact foreign. Defaults to IDN only for domestic contacts"`
	TaxAddressSame          *bool     `json:"tax_address_same,omitempty" jsonschema:"True if the tax address is the billing address (default)"`
	TaxAddress              *string   `json:"tax_address,omitempty"`
	PricesIncludeTax        *bool     `json:"prices_include_tax,omitempty" jsonschema:"Default for new documents: prices include VAT"`
	SalesTransactionType    *string   `json:"sales_transaction_type,omitempty" jsonschema:"Default e-Faktur document type for sales, default CTAS_INVOICE"`
	SalesTransactionCode    *string   `json:"sales_transaction_code,omitempty" jsonschema:"Default e-Faktur transaction code 01 to 10 for sales, default 04"`
	PurchaseTransactionType *string   `json:"purchase_transaction_type,omitempty" jsonschema:"Default e-Faktur document type for purchases, default CTAS_INVOICE"`
	PurchaseTransactionCode *string   `json:"purchase_transaction_code,omitempty" jsonschema:"Default e-Faktur transaction code 01 to 10 for purchases, default 04"`
	PaymentTermsDays        *int32    `json:"payment_terms_days,omitempty" jsonschema:"Default payment terms in days"`
	CreditLimit             *string   `json:"credit_limit,omitempty" jsonschema:"Credit limit as a decimal string; 0 for none"`
	ARAccountID             *string   `json:"ar_account_id,omitempty" jsonschema:"Receivable account id overriding the default; empty string clears it"`
	APAccountID             *string   `json:"ap_account_id,omitempty" jsonschema:"Payable account id overriding the default; empty string clears it"`
	Notes                   *string   `json:"notes,omitempty"`
	RequiresInvoiceNumber   *bool     `json:"requires_invoice_number,omitempty" jsonschema:"True if this supplier always issues an invoice: its bills then need supplier_invoice_number"`
}

// apply copies the given fields onto req.
func (f mcpContactFields) apply(req *Request) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	setB := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	set(&req.Name, f.Name)
	set(&req.Company, f.Company)
	setB(&req.IsCustomer, f.IsCustomer)
	setB(&req.IsSupplier, f.IsSupplier)
	setB(&req.IsEmployee, f.IsEmployee)
	setB(&req.IsForeign, f.IsForeign)
	if f.Emails != nil {
		req.Emails = *f.Emails
	}
	if f.Phones != nil {
		req.Phones = *f.Phones
	}
	set(&req.BillingAddress, f.BillingAddress)
	set(&req.BillingCity, f.BillingCity)
	set(&req.BillingPostalCode, f.BillingPostalCode)
	set(&req.ShippingAddress, f.ShippingAddress)
	set(&req.ShippingCity, f.ShippingCity)
	set(&req.ShippingPostalCode, f.ShippingPostalCode)
	if (f.TaxIDNumber != nil || f.TaxIDType != nil) && f.NITKU == nil {
		req.NITKU = "" // let normalize derive it from the new tax id
	}
	set(&req.TaxIDType, f.TaxIDType)
	set(&req.TaxIDNumber, f.TaxIDNumber)
	set(&req.TaxpayerName, f.TaxpayerName)
	set(&req.NITKU, f.NITKU)
	set(&req.NPPKP, f.NPPKP)
	setB(&req.IsPKP, f.IsPKP)
	set(&req.CountryCode, f.CountryCode)
	if f.TaxAddressSame != nil {
		v := *f.TaxAddressSame
		req.TaxAddressSame = &v
	}
	set(&req.TaxAddress, f.TaxAddress)
	setB(&req.PricesIncludeTax, f.PricesIncludeTax)
	set(&req.SalesTransactionType, f.SalesTransactionType)
	set(&req.SalesTransactionCode, f.SalesTransactionCode)
	set(&req.PurchaseTransactionType, f.PurchaseTransactionType)
	set(&req.PurchaseTransactionCode, f.PurchaseTransactionCode)
	if f.PaymentTermsDays != nil {
		req.PaymentTermsDays = *f.PaymentTermsDays
	}
	if f.CreditLimit != nil {
		v := strings.TrimSpace(*f.CreditLimit)
		if v == "" {
			v = "0"
		}
		d, err := decimal.NewFromString(v)
		if err != nil {
			return httpjson.Invalid(map[string]string{"credit_limit": "invalid_amount"})
		}
		req.CreditLimit = d
	}
	accountID := func(field string, dst **uuid.UUID, v *string) error {
		if v == nil {
			return nil
		}
		if strings.TrimSpace(*v) == "" {
			*dst = nil
			return nil
		}
		id, err := uuid.Parse(strings.TrimSpace(*v))
		if err != nil {
			return httpjson.Invalid(map[string]string{field: "invalid_account"})
		}
		*dst = &id
		return nil
	}
	if err := accountID("ar_account_id", &req.ARAccountID, f.ARAccountID); err != nil {
		return err
	}
	if err := accountID("ap_account_id", &req.APAccountID, f.APAccountID); err != nil {
		return err
	}
	set(&req.Notes, f.Notes)
	setB(&req.RequiresInvoiceNumber, f.RequiresInvoiceNumber)
	return nil
}

type mcpCreateContactIn struct {
	Code string `json:"code,omitempty" jsonschema:"Contact code; generated when omitted"`
	mcpContactFields
}

func mcpCreateContact(ctx context.Context, d *app.Deps, in mcpCreateContactIn) (sqlc.Contact, error) {
	req := Request{Code: in.Code, CreditLimit: money.Zero}
	if err := in.apply(&req); err != nil {
		return sqlc.Contact{}, err
	}
	var c sqlc.Contact
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		c, err = Create(ctx, tx, req)
		return err
	})
	return c, err
}

type mcpCreateContactsIn struct {
	Contacts []mcpCreateContactIn `json:"contacts" jsonschema:"1 to 200 contacts"`
}

// MaxBatch is the most rows a batch create tool takes.
const MaxBatch = 200

func mcpCreateContacts(ctx context.Context, d *app.Deps, in mcpCreateContactsIn) (map[string]any, error) {
	if len(in.Contacts) == 0 || len(in.Contacts) > MaxBatch {
		return nil, httpjson.Invalid(map[string]string{"contacts": "1_to_200"})
	}
	type row struct {
		ID   string `json:"id"`
		Code string `json:"code"`
		Name string `json:"name"`
	}
	out := make([]row, 0, len(in.Contacts))
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		for i, x := range in.Contacts {
			req := Request{Code: x.Code, CreditLimit: money.Zero}
			err := x.apply(&req)
			var c sqlc.Contact
			if err == nil {
				c, err = Create(ctx, tx, req)
			}
			if err != nil {
				return httpjson.Prefix(err, "contacts."+strconv.Itoa(i)+".")
			}
			out = append(out, row{ID: c.ID.String(), Code: c.Code, Name: c.Name})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": len(out), "contacts": out}, nil
}

type mcpUpdateContactIn struct {
	ID      string  `json:"id,omitempty" jsonschema:"Contact id; or give code"`
	Code    string  `json:"code,omitempty" jsonschema:"Current contact code, e.g. C-0001, to find the contact"`
	NewCode *string `json:"new_code,omitempty" jsonschema:"New contact code"`
	mcpContactFields
	IsArchived *bool `json:"is_archived,omitempty" jsonschema:"True archives the contact, false restores it"`
}

func mcpUpdateContact(ctx context.Context, d *app.Deps, in mcpUpdateContactIn) (sqlc.Contact, error) {
	var c sqlc.Contact
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		cur, err := mcpContactRef{ID: in.ID, Code: in.Code}.resolve(ctx, tx)
		if err != nil {
			return err
		}
		req := RequestFrom(cur)
		if err := in.mcpContactFields.apply(&req); err != nil {
			return err
		}
		if in.NewCode != nil && strings.TrimSpace(*in.NewCode) != "" {
			req.Code = *in.NewCode
		}
		if in.IsArchived != nil {
			req.IsArchived = *in.IsArchived
		}
		c, err = Update(ctx, tx, cur.ID, req)
		return err
	})
	return c, err
}
