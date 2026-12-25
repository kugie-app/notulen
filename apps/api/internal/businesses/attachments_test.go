package businesses_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/storage"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

// member sets the signed-in user's role and per-module override.
func member(t *testing.T, c *apitest.Client, role, override string) {
	t.Helper()
	var perms *string
	if override != "" {
		perms = &override
	}
	if _, err := c.Deps.Pool.Exec(context.Background(), `UPDATE memberships SET role = $2, permissions = $3::jsonb WHERE business_id = $1`, c.BusinessID, role, perms); err != nil {
		t.Fatal(err)
	}
}

// addFile records an attachment without touching storage. A nil entityID is a
// file that is not on a document yet; mine sets the signed-in user as uploader.
func addFile(t *testing.T, c *apitest.Client, entity string, entityID *uuid.UUID, mine bool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := c.Deps.Pool.QueryRow(context.Background(), `
		INSERT INTO attachments (business_id, object_key, file_name, content_type, size_bytes, entity, entity_id, uploaded_by)
		VALUES ($1, $2, 'file.pdf', 'application/pdf', 10, $3, $4,
		        CASE WHEN $5 THEN (SELECT user_id FROM memberships WHERE business_id = $1) END) RETURNING id`,
		c.BusinessID, "test/"+uuid.NewString(), entity, entityID, mine).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func withStorage(t *testing.T, c *apitest.Client) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "localhost:9010", 300*time.Millisecond)
	if err != nil {
		t.Skip("local S3 not reachable on :9010")
	}
	conn.Close()
	files, err := storage.New(context.Background(), storage.Config{Endpoint: "localhost:9010", AccessKey: "notulen", SecretKey: "notulen-secret", Bucket: "notulen-backup-test", Region: "us-east-1"})
	if err != nil {
		t.Skipf("local S3: %v", err)
	}
	c.Deps.Files = files
}

var attachmentKinds = map[string]string{
	"sales_invoice": "sales", "purchase_bill": "purchases", "expense": "expenses", "bank_statement_import": "bank",
}

func TestAttachmentsNeedModuleView(t *testing.T) {
	c := apitest.New(t)
	for entity, module := range attachmentKinds {
		t.Run(entity, func(t *testing.T) {
			doc := uuid.New()
			id := addFile(t, c, entity, &doc, false)
			list := c.B("/attachments?entity=" + entity + "&entity_id=" + doc.String())
			file := c.B("/attachments/" + id.String())

			member(t, c, "staff", `{"`+module+`": []}`)
			if st, b := c.Raw("GET", list, nil); st != http.StatusForbidden {
				t.Errorf("list without access: %d %s", st, b)
			}
			if st, b := c.Raw("GET", file+"/download", nil); st != http.StatusForbidden {
				t.Errorf("download without access: %d %s", st, b)
			}
			if st, b := c.Raw("DELETE", file, nil); st != http.StatusForbidden {
				t.Errorf("delete without access: %d %s", st, b)
			}

			member(t, c, "viewer", "")
			var rows []struct{ ID uuid.UUID }
			c.Do("GET", list, nil, &rows)
			if len(rows) != 1 || rows[0].ID != id {
				t.Errorf("viewer list: %+v", rows)
			}
			if st, b := c.Raw("DELETE", file, nil); st != http.StatusForbidden {
				t.Errorf("viewer delete: %d %s", st, b)
			}

			member(t, c, "staff", `{"`+module+`": ["view", "edit"]}`)
			c.Do("DELETE", file, nil, nil)
			c.Do("GET", list, nil, &rows)
			if len(rows) != 0 {
				t.Errorf("file still listed after delete: %+v", rows)
			}
		})
	}
}

func TestAttachmentsUnknownEntityFailsClosed(t *testing.T) {
	c := apitest.New(t)
	doc := uuid.New()
	id := addFile(t, c, "", &doc, false)
	member(t, c, "staff", "")
	if st, b := c.Raw("GET", c.B("/attachments?entity=&entity_id="+doc.String()), nil); st != http.StatusForbidden {
		t.Errorf("list: %d %s", st, b)
	}
	if st, b := c.Raw("GET", c.B("/attachments/"+id.String()+"/download"), nil); st != http.StatusForbidden {
		t.Errorf("download: %d %s", st, b)
	}
}

func TestAttachmentsUploaderCanTakeBackUnlinkedFile(t *testing.T) {
	c := apitest.New(t)
	doc := uuid.New()
	mine, other, linked := addFile(t, c, "expense", nil, true), addFile(t, c, "expense", nil, false), addFile(t, c, "expense", &doc, true)
	member(t, c, "staff", `{"expenses": ["view", "create"]}`)
	c.Do("DELETE", c.B("/attachments/"+mine.String()), nil, nil)
	for name, id := range map[string]uuid.UUID{"someone else's": other, "linked": linked} {
		if st, b := c.Raw("DELETE", c.B("/attachments/"+id.String()), nil); st != http.StatusForbidden {
			t.Errorf("%s file: %d %s", name, st, b)
		}
	}
}

func TestAttachmentUploadNeedsCreateOrEdit(t *testing.T) {
	c := apitest.New(t)
	withStorage(t, c)
	up := func(entity string) (int, []byte) {
		return c.Upload(c.B("/attachments"), "file", "a.txt", []byte("hello"), map[string]string{"entity": entity, "entity_id": uuid.NewString()})
	}
	for entity, module := range attachmentKinds {
		member(t, c, "viewer", "")
		if st, b := up(entity); st != http.StatusForbidden {
			t.Errorf("%s: viewer upload: %d %s", entity, st, b)
		}
		for _, action := range []string{"create", "edit"} {
			member(t, c, "viewer", `{"`+module+`": ["view", "`+action+`"]}`)
			st, b := up(entity)
			if st != http.StatusCreated {
				t.Fatalf("%s: upload with %s: %d %s", entity, action, st, b)
			}
			var att struct{ ID uuid.UUID }
			_ = json.Unmarshal(b, &att)
			var link struct{ URL string }
			c.Do("GET", c.B("/attachments/"+att.ID.String()+"/download"), nil, &link)
			if link.URL == "" {
				t.Errorf("%s: no download link", entity)
			}
		}
	}
	member(t, c, "owner", "")
	if st, b := up("something_else"); st != http.StatusUnprocessableEntity {
		t.Errorf("unknown entity: %d %s", st, b)
	}
}
