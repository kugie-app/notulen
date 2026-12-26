package mcp

import (
	"net/url"
	"slices"
	"strings"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Permission is one line on the consent screen: a group of tools the person
// approving a connection can tick. Write permissions need Notulen Pro.
type Permission struct {
	Key   string `json:"key"`
	Write bool   `json:"write"`
	// Free write permissions (the business profile) need no Pro plan.
	Free bool `json:"free,omitempty"`
}

// Permissions in the order the consent screen lists them.
var Permissions = []Permission{
	{Key: "read_documents"},
	{Key: "read_books"},
	{Key: "write_documents", Write: true},
	{Key: "write_payments", Write: true},
	{Key: "write_books", Write: true},
	{Key: "write_settings", Write: true, Free: true},
}

// toolPermission maps every MCP tool to the permission that unlocks it. A
// tool missing here is never offered to an OAuth connection (fail closed);
// a test keeps this map complete. get_business is always available.
var toolPermission = map[string]string{
	"list_invoices": "read_documents", "get_invoice": "read_documents", "ar_ageing": "read_documents",
	"list_bills": "read_documents", "get_bill": "read_documents", "ap_ageing": "read_documents",
	"list_reimbursements": "read_documents", "get_reimbursement": "read_documents", "get_budget": "read_books",
	"list_purchase_requests": "read_documents", "get_purchase_request": "read_documents",
	"list_expenses": "read_documents", "list_contacts": "read_documents", "get_contact": "read_documents",

	"list_accounts": "read_books", "get_account_ledger": "read_books", "list_journals": "read_books",
	"get_journal": "read_books", "trial_balance": "read_books", "search": "read_books",
	"vat_summary": "read_books", "list_unreconciled": "read_books", "get_actions": "read_books",
	"list_imports": "read_books", "get_import": "read_books", "preview_import": "read_books",
	"list_import_presets": "read_books", "list_statement_formats": "read_books",
	"profit_loss": "read_books", "balance_sheet": "read_books", "cash_flow": "read_books", "general_ledger": "read_books",

	"create_invoice": "write_documents", "create_bill": "write_documents", "create_expense": "write_documents",
	"create_purchase_request": "write_documents",
	"void_invoice":            "write_documents", "void_bill": "write_documents", "void_expense": "write_documents",
	"update_expense": "write_documents", "create_contact": "write_documents", "update_contact": "write_documents",

	"record_payment": "write_payments", "record_bill_payment": "write_payments",
	"void_payment": "write_payments", "void_bill_payment": "write_payments",
	"create_customer_deposit": "write_payments", "apply_customer_deposit": "write_payments", "void_customer_deposit": "write_payments",

	"create_journal": "write_books", "reverse_journal": "write_books", "categorize_statement_line": "write_books",
	"commit_import": "write_books", "undo_import": "write_books",
	"upload_import": "write_books", "add_import_file": "write_books", "import_statement": "write_books",
	"create_account": "write_books", "update_account": "write_books", "set_opening_balances": "write_books",
	"create_bank_transfer": "write_books", "void_bank_transfer": "write_books",
	"create_bank_transaction": "write_books", "void_bank_transaction": "write_books",
	"create_contacts": "write_documents", "create_accounts": "write_books",

	"update_business": "write_settings", "set_business_logo": "write_settings",
}

// alwaysAllowed tools need no permission: the agent must be able to tell
// which business it is in.
const alwaysAllowed = "get_business"

// permitted reports whether a connection with these permissions may use the
// tool. nil permissions mean every tool (service tokens, older connections).
func permitted(perms []string, tool string) bool {
	if tool == alwaysAllowed {
		return true
	}
	p, ok := toolPermission[tool]
	if !ok {
		return false
	}
	return perms == nil || slices.Contains(perms, p)
}

// PermissionState is a permission as offered for one business.
type PermissionState struct {
	Permission
	// Available is false when the plan (writes need Pro) or the person's role
	// rules it out. Reason says which: "pro" or "role".
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// permissionsFor lists the permissions the person approving can grant in b.
func permissionsFor(cfg *config.Config, b tenancy.Business) []PermissionState {
	pro := plans.For(cfg, b).MCPWrite
	out := make([]PermissionState, 0, len(Permissions))
	for _, p := range Permissions {
		s := PermissionState{Permission: p}
		roleOK := false
		for _, t := range app.MCPTools() {
			if toolPermission[t.Name] == p.Key && (t.Module == "" || b.Can(t.Module, t.Action)) {
				roleOK = true
				break
			}
		}
		switch {
		case !roleOK:
			s.Reason = "role"
		case p.Write && !p.Free && !pro:
			s.Reason = "pro"
		default:
			s.Available = true
		}
		out = append(out, s)
	}
	return out
}

// clientBrand names the well-known app a client belongs to, judged only by
// where its codes go: every redirect URI must be https on that app's own
// domain. The client's self-chosen name never decides it, so an app that
// calls itself "Claude" does not get Claude's logo.
func clientBrand(redirectURIs []string) string {
	brand := ""
	for _, raw := range redirectURIs {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" {
			return ""
		}
		b := brandOfHost(strings.ToLower(u.Hostname()))
		if b == "" || (brand != "" && b != brand) {
			return ""
		}
		brand = b
	}
	return brand
}

func brandOfHost(h string) string {
	is := func(domains ...string) bool {
		for _, d := range domains {
			if h == d || strings.HasSuffix(h, "."+d) {
				return true
			}
		}
		return false
	}
	switch {
	case is("claude.ai", "claude.com", "anthropic.com"):
		return "claude"
	case is("chatgpt.com", "openai.com"):
		return "chatgpt"
	case is("grok.com", "x.ai"):
		return "grok"
	case is("n8n.cloud", "n8n.io"):
		return "n8n"
	}
	return ""
}
