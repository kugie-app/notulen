// Package approvals decides who has to approve an employee's request and
// keeps the decisions (PRO-2026). A document opens a round of steps with
// Open; Decide moves it on. Steps are, in order: the head of the submitter's
// department, finance (accountant or admin), and an owner. Which of them a
// request needs depends on its amount (Tier).
//
// Nobody approves their own request: a step only the submitter could take is
// left out. Who may take a waiting step is read live from the approval_waiting
// view, so a new department head takes over what is already waiting. An owner
// can take any step, so a request can't get stuck on someone who is away.
package approvals

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Step kinds, in the order they are asked.
const (
	Head    = "head"
	Finance = "finance"
	Owner   = "owner"
)

var order = map[string]int{Head: 0, Finance: 1, Owner: 2}

// Step is one approval on a document.
type Step struct {
	ID            uuid.UUID  `json:"id"`
	Round         int        `json:"round"`
	Position      int        `json:"position"`
	Kind          string     `json:"kind"`
	Status        string     `json:"status"` // pending, waiting, approved, returned, rejected, cancelled
	DecidedBy     *uuid.UUID `json:"decided_by"`
	DecidedByName string     `json:"decided_by_name"`
	DecidedAt     *time.Time `json:"decided_at"`
	Note          string     `json:"note"`
	// Approvers names who can take a waiting step.
	Approvers []string `json:"approvers"`
}

// Request is a document asking for approval.
type Request struct {
	Entity       string
	EntityID     uuid.UUID
	DepartmentID *uuid.UUID
	SubmittedBy  uuid.UUID
	Total        money.D
	Tiers        []Tier
	// NeedOwner adds an owner step whatever the amount: the request goes over a budget.
	NeedOwner bool
}

// eligible lists the members who could take a step of kind, the submitter left out.
func eligible(ctx context.Context, q dbx.Querier, r Request, kind string) ([]Person, error) {
	rows, err := q.Query(ctx, `
		SELECT m.user_id, u.name FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.business_id = $1 AND m.user_id <> $2 AND CASE $3::text
			WHEN 'head' THEN m.user_id = (SELECT head_user_id FROM departments WHERE business_id = $1 AND id = $4)
			WHEN 'finance' THEN m.role IN ('accountant','admin')
			ELSE m.role = 'owner' END
		ORDER BY u.name`, tenancy.From(ctx).ID, r.SubmittedBy, kind, r.DepartmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Planned is a step a request would get, and who could take it.
type Planned struct {
	Kind      string   `json:"kind"`
	Approvers []string `json:"approvers"`
}

// Plan works out the steps for r. It is empty when nobody else can approve,
// which only happens to an owner with no one above or beside them.
func Plan(ctx context.Context, q dbx.Querier, r Request) ([]Planned, error) {
	type step struct {
		kind string
		who  []Person
	}
	var steps []step
	kinds := StepsFor(r.Tiers, r.Total)
	if r.NeedOwner && !slices.Contains(kinds, Owner) {
		kinds = append(slices.Clone(kinds), Owner)
	}
	for _, k := range kinds {
		who, err := eligible(ctx, q, r, k)
		if err != nil {
			return nil, err
		}
		if len(who) == 0 {
			continue
		}
		if len(who) == 1 {
			// Don't ask the same person twice: their later step covers both.
			kept := steps[:0]
			for _, s := range steps {
				if len(s.who) != 1 || s.who[0].ID != who[0].ID {
					kept = append(kept, s)
				}
			}
			steps = kept
		}
		steps = append(steps, step{k, who})
	}
	if len(steps) == 0 {
		who, err := eligible(ctx, q, r, Owner)
		if err != nil {
			return nil, err
		}
		if len(who) > 0 {
			steps = append(steps, step{Owner, who})
		}
	}
	out := make([]Planned, 0, len(steps))
	for _, s := range steps {
		p := Planned{Kind: s.kind}
		for _, w := range s.who {
			p.Approvers = append(p.Approvers, w.Name)
		}
		out = append(out, p)
	}
	return out, nil
}

// Open starts a round for r. It returns false when nobody else can approve
// (see Plan): the request then counts as approved.
func Open(ctx context.Context, q dbx.Querier, r Request) (bool, error) {
	b := tenancy.From(ctx)
	steps, err := Plan(ctx, q, r)
	if err != nil || len(steps) == 0 {
		return false, err
	}
	var round int
	if err := q.QueryRow(ctx, `SELECT COALESCE(max(round), 0) + 1 FROM approval_steps WHERE business_id = $1 AND entity = $2 AND entity_id = $3`,
		b.ID, r.Entity, r.EntityID).Scan(&round); err != nil {
		return false, err
	}
	for i, s := range steps {
		status := "pending"
		if i == 0 {
			status = "waiting"
		}
		if _, err := q.Exec(ctx, `INSERT INTO approval_steps (business_id, entity, entity_id, round, position, kind, department_id, submitted_by, status, waiting_since)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9, CASE WHEN $9 = 'waiting' THEN now() END)`, b.ID, r.Entity, r.EntityID, round, i+1, s.Kind, r.DepartmentID, r.SubmittedBy, status); err != nil {
			return false, err
		}
	}
	return true, nil
}

// CanDecide reports whether the caller may take the document's waiting step.
func CanDecide(ctx context.Context, q dbx.Querier, entity string, id uuid.UUID) (bool, error) {
	b := tenancy.From(ctx)
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM approval_waiting WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND user_id = $4)
		    OR EXISTS (SELECT 1 FROM approval_steps WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND status = 'waiting'
		               AND $5 AND submitted_by IS DISTINCT FROM $4)`, b.ID, entity, id, b.UserID, b.Role == "owner").Scan(&ok)
	return ok, err
}

// Involved reports whether the caller may take, or took, a step on the document.
func Involved(ctx context.Context, q dbx.Querier, entity string, id uuid.UUID) (bool, error) {
	b := tenancy.From(ctx)
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM approval_waiting WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND user_id = $4)
		    OR EXISTS (SELECT 1 FROM approval_steps WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND decided_by = $4)`,
		b.ID, entity, id, b.UserID).Scan(&ok)
	return ok, err
}

var errNotWaiting = httpjson.Conflict("not_waiting", "this request was already decided or changed; reload it")

// Decide records the caller's decision on stepID, which must be the step they
// were shown: a repeated click can't approve the next step too. decision is
// approved, returned or rejected. done is true when the last step was approved.
func Decide(ctx context.Context, q dbx.Querier, entity string, id, stepID uuid.UUID, decision, note string) (done bool, err error) {
	b := tenancy.From(ctx)
	var round, pos int
	var status string
	err = q.QueryRow(ctx, `SELECT round, position, status FROM approval_steps WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND id = $4 FOR UPDATE`,
		b.ID, entity, id, stepID).Scan(&round, &pos, &status)
	if dbx.IsNoRows(err) || (err == nil && status != "waiting") {
		return false, errNotWaiting
	}
	if err != nil {
		return false, err
	}
	ok, err := CanDecide(ctx, q, entity, id)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, httpjson.ErrForbidden
	}
	if _, err := q.Exec(ctx, `UPDATE approval_steps SET status = $3, decided_by = $4, decided_at = now(), note = $5 WHERE business_id = $1 AND id = $2`,
		b.ID, stepID, decision, b.UserID, note); err != nil {
		return false, err
	}
	if decision != "approved" {
		_, err := q.Exec(ctx, `UPDATE approval_steps SET status = 'cancelled' WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND status = 'pending'`, b.ID, entity, id)
		return false, err
	}
	tag, err := q.Exec(ctx, `UPDATE approval_steps SET status = 'waiting', waiting_since = now() WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND round = $4 AND position = $5 AND status = 'pending'`,
		b.ID, entity, id, round, pos+1)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 0, nil
}

// Cancel closes the open steps of a document its submitter took back.
func Cancel(ctx context.Context, q dbx.Querier, entity string, id uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE approval_steps SET status = 'cancelled' WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND status IN ('waiting','pending')`,
		tenancy.From(ctx).ID, entity, id)
	return err
}

// LastDecider returns who made the latest decision of the current round.
func LastDecider(ctx context.Context, q dbx.Querier, entity string, id uuid.UUID) (*uuid.UUID, error) {
	var who *uuid.UUID
	err := q.QueryRow(ctx, `SELECT decided_by FROM approval_steps s WHERE business_id = $1 AND entity = $2 AND entity_id = $3
		AND round = (SELECT max(round) FROM approval_steps WHERE business_id = $1 AND entity = $2 AND entity_id = $3)
		AND status IN ('approved','returned','rejected') ORDER BY position DESC LIMIT 1`, tenancy.From(ctx).ID, entity, id).Scan(&who)
	if dbx.IsNoRows(err) {
		return nil, nil
	}
	return who, err
}

// Reopen undoes the latest decision of the current round, so that step waits
// again. It returns false when the round has no decision to undo.
func Reopen(ctx context.Context, q dbx.Querier, entity string, id uuid.UUID) (bool, error) {
	b := tenancy.From(ctx)
	var last uuid.UUID
	var round, pos int
	err := q.QueryRow(ctx, `SELECT id, round, position FROM approval_steps WHERE business_id = $1 AND entity = $2 AND entity_id = $3
		AND round = (SELECT max(round) FROM approval_steps WHERE business_id = $1 AND entity = $2 AND entity_id = $3)
		AND status IN ('approved','returned','rejected') ORDER BY position DESC LIMIT 1 FOR UPDATE`, b.ID, entity, id).Scan(&last, &round, &pos)
	if dbx.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := q.Exec(ctx, `UPDATE approval_steps SET status = 'pending' WHERE business_id = $1 AND entity = $2 AND entity_id = $3 AND round = $4 AND position > $5`,
		b.ID, entity, id, round, pos); err != nil {
		return false, err
	}
	_, err = q.Exec(ctx, `UPDATE approval_steps SET status = 'waiting', decided_by = NULL, decided_at = NULL, note = '', waiting_since = now(), reminded_at = NULL WHERE business_id = $1 AND id = $2`, b.ID, last)
	return true, err
}

// Steps lists every round of a document, oldest first.
func Steps(ctx context.Context, q dbx.Querier, entity string, id uuid.UUID) ([]Step, error) {
	rows, err := q.Query(ctx, `
		SELECT s.id, s.round, s.position, s.kind, s.status, s.decided_by, COALESCE(u.name, ''), s.decided_at, s.note,
			ARRAY(SELECT w.name FROM approval_waiting w WHERE w.step_id = s.id ORDER BY w.name)
		FROM approval_steps s LEFT JOIN users u ON u.id = s.decided_by
		WHERE s.business_id = $1 AND s.entity = $2 AND s.entity_id = $3 ORDER BY s.round, s.position`, tenancy.From(ctx).ID, entity, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Step{}
	for rows.Next() {
		var s Step
		if err := rows.Scan(&s.ID, &s.Round, &s.Position, &s.Kind, &s.Status, &s.DecidedBy, &s.DecidedByName, &s.DecidedAt, &s.Note, &s.Approvers); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Person is someone to notify.
type Person struct {
	ID                  uuid.UUID
	Name, Email, Locale string
}

// Waiting lists who can take the document's waiting step.
func Waiting(ctx context.Context, q dbx.Querier, entity string, id uuid.UUID) ([]Person, error) {
	rows, err := q.Query(ctx, `SELECT user_id, name, email, locale FROM approval_waiting WHERE business_id = $1 AND entity = $2 AND entity_id = $3 ORDER BY name`,
		tenancy.From(ctx).ID, entity, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name, &p.Email, &p.Locale); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
