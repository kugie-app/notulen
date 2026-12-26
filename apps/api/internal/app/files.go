package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
)

// FileAction is what is being done to an attachment.
type FileAction string

const (
	FileView   FileAction = "view"
	FileAdd    FileAction = "add"
	FileRemove FileAction = "remove"
)

// File is the attachment being checked. EntityID is nil until the document it
// was uploaded for is saved. UploadedBy is nil when listing a document's files.
type File struct {
	Entity     string
	EntityID   *uuid.UUID
	UploadedBy *uuid.UUID
}

// FileGuard decides on one file, after the module permission was checked.
type FileGuard func(ctx context.Context, q dbx.Querier, act FileAction, f File) error

var fileGuards = map[string]FileGuard{}

// GuardFiles adds a per-document check for files on entity, for documents
// where module permission alone isn't enough (e.g. only the submitter's own).
func GuardFiles(entity string, g FileGuard) { fileGuards[entity] = g }

// CheckFile runs the guard for f's entity, if it has one.
func CheckFile(ctx context.Context, q dbx.Querier, act FileAction, f File) error {
	if g := fileGuards[f.Entity]; g != nil {
		return g(ctx, q, act, f)
	}
	return nil
}
