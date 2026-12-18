// Package modules imports every feature module so its init() registers routes,
// business seeding hooks, synced tables and background workers. Add new
// modules here.
package modules

import (
	_ "github.com/kugie-app/notulen/apps/api/internal/contacts"
	_ "github.com/kugie-app/notulen/apps/api/internal/ledger"
)
