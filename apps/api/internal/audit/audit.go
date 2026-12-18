// Package audit writes the per-business activity trail for people and agents.
package audit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Entry is one audit record.
type Entry struct {
	Action   string // create, update, delete, post, void, send, import, lock, ...
	Entity   string // sales_invoice, contact, account, ...
	EntityID uuid.UUID
	Summary  string // short human text, e.g. "INV/2026/12/0003 Rp1.110.000"
	Changes  any    // optional before/after
}

// Record writes e for the business and actor in ctx. Use the same Querier as
// the change so the trail commits or rolls back with it.
func Record(ctx context.Context, q dbx.Querier, e Entry) error {
	b := tenancy.From(ctx)
	actorType, actorID, actorName := "user", &b.UserID, b.UserName
	if b.Agent != "" {
		actorType, actorName = "agent", b.Agent+" (via "+b.UserName+")"
	}
	if v, ok := ctx.Value(actorKey{}).(string); ok {
		actorType = v
	}
	var changes []byte
	if e.Changes != nil {
		changes, _ = json.Marshal(e.Changes)
	}
	var entityID *uuid.UUID
	if e.EntityID != uuid.Nil {
		entityID = &e.EntityID
	}
	_, err := q.Exec(ctx, `
		INSERT INTO audit_log (business_id, actor_type, actor_id, actor_name, action, entity, entity_id, summary, changes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		b.ID, actorType, actorID, actorName, e.Action, e.Entity, entityID, e.Summary, changes)
	return err
}

type actorKey struct{}

// AsImport marks audit entries written with ctx as coming from an importer.
func AsImport(ctx context.Context) context.Context { return context.WithValue(ctx, actorKey{}, "import") }

// AsSystem marks entries as written by a background job.
func AsSystem(ctx context.Context) context.Context { return context.WithValue(ctx, actorKey{}, "system") }
