package tenancy

// Module is an area of the app that permissions are granted on (PRO-2004).
type Module string

const (
	ModSales      Module = "sales"
	ModPurchases  Module = "purchases"
	ModExpenses   Module = "expenses"
	ModBank       Module = "bank"
	ModContacts   Module = "contacts"
	ModInventory  Module = "inventory"
	ModAssets     Module = "assets"
	ModLedger     Module = "ledger" // chart of accounts, journals, periods
	ModTax        Module = "tax"
	ModReports    Module = "reports"
	ModSettings   Module = "settings"
	ModUsers      Module = "users"
	ModImports    Module = "imports"
)

// AllModules lists every module in display order.
var AllModules = []Module{ModSales, ModPurchases, ModExpenses, ModBank, ModContacts, ModInventory, ModAssets, ModLedger, ModTax, ModReports, ModSettings, ModUsers, ModImports}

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
		g := all(ModSales, ModPurchases, ModExpenses, ModBank, ModContacts, ModInventory, ModAssets, ModLedger, ModTax, ModReports, ModImports)
		g[ModSettings] = []Action{View}
		g[ModUsers] = []Action{View}
		return g
	case "staff":
		g := Grants{}
		for _, m := range []Module{ModSales, ModPurchases, ModExpenses, ModContacts, ModInventory} {
			g[m] = []Action{View, Create, Edit}
		}
		g[ModBank] = []Action{View}
		g[ModReports] = []Action{View}
		return g
	case "viewer":
		g := Grants{}
		for _, m := range AllModules {
			if m != ModUsers && m != ModSettings {
				g[m] = []Action{View}
			}
		}
		return g
	}
	return Grants{}
}
