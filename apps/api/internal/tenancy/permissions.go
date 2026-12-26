package tenancy

// Module is an area of the app that permissions are granted on (PRO-2004).
type Module string

const (
	ModSales     Module = "sales"
	ModPurchases Module = "purchases"
	ModExpenses  Module = "expenses"
	// ModReimbursements lets a member submit and follow their own requests.
	// Seeing everyone's, and paying them, comes with ModExpenses; approving
	// comes from the approval rules (package approvals).
	ModReimbursements Module = "reimbursements"
	ModBank           Module = "bank"
	ModContacts       Module = "contacts"
	ModInventory      Module = "inventory"
	ModAssets         Module = "assets"
	ModLedger         Module = "ledger" // chart of accounts, journals, periods
	ModTax            Module = "tax"
	ModReports        Module = "reports"
	ModSettings       Module = "settings"
	ModUsers          Module = "users"
	ModImports        Module = "imports"
	// ModBackups covers full data exports (download of every record).
	ModBackups Module = "backups"
)

// AllModules lists every module in display order.
var AllModules = []Module{ModSales, ModPurchases, ModExpenses, ModReimbursements, ModBank, ModContacts, ModInventory, ModAssets, ModLedger, ModTax, ModReports, ModSettings, ModUsers, ModImports, ModBackups}

// Action is what is being done.
type Action string

const (
	View   Action = "view"
	Create Action = "create"
	Edit   Action = "edit"
	Delete Action = "delete"
)

var allActions = []Action{View, Create, Edit, Delete}

// Grants is a role's permission set: module -> actions.
type Grants map[Module][]Action

// Has reports whether g grants action on module.
func (g Grants) Has(m Module, a Action) bool {
	for _, x := range g[m] {
		if x == a {
			return true
		}
	}
	return false
}

func all(mods ...Module) Grants {
	g := Grants{}
	for _, m := range mods {
		g[m] = allActions
	}
	return g
}

// RoleDefaults is the default matrix for each role. A membership's
// permissions column overrides individual modules.
func RoleDefaults(role string) Grants {
	switch role {
	case "owner", "admin":
		return all(AllModules...)
	case "accountant":
		g := all(ModSales, ModPurchases, ModExpenses, ModReimbursements, ModBank, ModContacts, ModInventory, ModAssets, ModLedger, ModTax, ModReports, ModImports)
		g[ModSettings] = []Action{View}
		g[ModUsers] = []Action{View}
		g[ModBackups] = []Action{View, Create}
		return g
	case "staff":
		g := Grants{}
		for _, m := range []Module{ModSales, ModPurchases, ModExpenses, ModContacts, ModInventory} {
			g[m] = []Action{View, Create, Edit}
		}
		g[ModBank] = []Action{View}
		g[ModReports] = []Action{View}
		g[ModReimbursements] = allActions // their own only
		return g
	case "employee":
		return all(ModReimbursements)
	case "viewer":
		g := Grants{}
		for _, m := range AllModules {
			if m != ModUsers && m != ModSettings && m != ModBackups {
				g[m] = []Action{View}
			}
		}
		return g
	}
	return Grants{}
}

// AllActions lists every action in display order.
func AllActions() []Action { return append([]Action(nil), allActions...) }

// ValidateGrants checks a per-member override: known modules and actions
// only, and any action other than view implies view. It returns field errors
// keyed permissions.<module>.
func ValidateGrants(g Grants) map[string]string {
	known := map[Module]bool{}
	for _, m := range AllModules {
		known[m] = true
	}
	f := map[string]string{}
	for m, acts := range g {
		if !known[m] {
			f["permissions."+string(m)] = "unknown_module"
			continue
		}
		hasView := false
		for _, a := range acts {
			switch a {
			case View:
				hasView = true
			case Create, Edit, Delete:
			default:
				f["permissions."+string(m)] = "unknown_action"
			}
		}
		if len(acts) > 0 && !hasView && f["permissions."+string(m)] == "" {
			f["permissions."+string(m)] = "view_required"
		}
	}
	return f
}
