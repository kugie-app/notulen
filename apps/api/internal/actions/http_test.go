package actions_test

import (
	"net/http"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestActionEndpoints(t *testing.T) {
	c := apitest.New(t)
	var list []map[string]any
	c.Do("GET", c.B("/actions"), nil, &list)
	c.Do("POST", c.B("/actions/snooze"), map[string]any{"key": "close_month:2026-11", "until": "2099-01-01"}, nil)
	c.Do("POST", c.B("/actions/dismiss"), map[string]any{"key": "mappings_missing"}, nil)
	c.Do("GET", c.B("/actions?all=true"), nil, &list)
	c.Do("POST", c.B("/actions/restore"), map[string]any{"key": "mappings_missing"}, nil)
	if st, _ := c.Raw("POST", c.B("/actions/snooze"), map[string]any{"key": ""}); st != http.StatusUnprocessableEntity {
		t.Fatalf("empty key %d", st)
	}
}
