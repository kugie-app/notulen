// Package modules imports every feature module so its init() registers routes,
// business seeding hooks, synced tables and background workers. Add new
// modules here.
package modules

import (
	_ "github.com/kugie-app/notulen/apps/api/internal/actions"
	_ "github.com/kugie-app/notulen/apps/api/internal/actionsources"
	_ "github.com/kugie-app/notulen/apps/api/internal/approvals"
	_ "github.com/kugie-app/notulen/apps/api/internal/assets"
	_ "github.com/kugie-app/notulen/apps/api/internal/backup"
	_ "github.com/kugie-app/notulen/apps/api/internal/banking"
	_ "github.com/kugie-app/notulen/apps/api/internal/budgets"
	_ "github.com/kugie-app/notulen/apps/api/internal/contacts"
	_ "github.com/kugie-app/notulen/apps/api/internal/emailx"
	_ "github.com/kugie-app/notulen/apps/api/internal/expenses"
	_ "github.com/kugie-app/notulen/apps/api/internal/imports"
	_ "github.com/kugie-app/notulen/apps/api/internal/inventory"
	_ "github.com/kugie-app/notulen/apps/api/internal/items"
	_ "github.com/kugie-app/notulen/apps/api/internal/ledger"
	_ "github.com/kugie-app/notulen/apps/api/internal/mcp"
	_ "github.com/kugie-app/notulen/apps/api/internal/plans"
	_ "github.com/kugie-app/notulen/apps/api/internal/portfolio"
	_ "github.com/kugie-app/notulen/apps/api/internal/purchaserequests"
	_ "github.com/kugie-app/notulen/apps/api/internal/purchases"
	_ "github.com/kugie-app/notulen/apps/api/internal/reimbursements"
	_ "github.com/kugie-app/notulen/apps/api/internal/reports"
	_ "github.com/kugie-app/notulen/apps/api/internal/sales"
	_ "github.com/kugie-app/notulen/apps/api/internal/search"
	_ "github.com/kugie-app/notulen/apps/api/internal/tax"
	_ "github.com/kugie-app/notulen/apps/api/internal/toolleads"
	_ "github.com/kugie-app/notulen/apps/api/internal/vat"
)
