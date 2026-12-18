package sales

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
)

// RunRemindersFor runs the reminder job for one business only, so tests that
// share a database with other packages don't count each other's sends.
func RunRemindersFor(ctx context.Context, d *app.Deps, bizID uuid.UUID, now time.Time) (int, error) {
	return remindBusiness(ctx, d, bizID, plans.Today(now))
}
