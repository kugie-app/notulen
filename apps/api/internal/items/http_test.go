package items_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type unitRow struct {
	ID              string  `json:"id"`
	Code            string  `json:"code"`
	IsArchived      bool    `json:"is_archived"`
	CoretaxUnitCode *string `json:"coretax_unit_code"`
}

func TestUnitCoretaxCodeAndArchivedFilter(t *testing.T) {
	c := apitest.New(t)
	var units []unitRow
	c.Do("GET", c.B("/units"), nil, &units)
	byCode := map[string]unitRow{}
	for _, u := range units {
		byCode[u.Code] = u
	}
	if u := byCode["PCS"]; u.CoretaxUnitCode == nil || *u.CoretaxUnitCode != "UM.0021" {
		t.Fatalf("PCS coretax code: %+v", u)
	}
	if u := byCode["KG"]; u.CoretaxUnitCode == nil || *u.CoretaxUnitCode != "UM.0003" {
		t.Fatalf("KG coretax code: %+v", u)
	}

	if st, body := c.Raw("POST", c.B("/units"), map[string]any{"code": "SAK", "coretax_unit_code": "UM.9999"}); st != 422 {
		t.Fatalf("invalid code accepted: %d %s", st, body)
	}
	var sak unitRow
	c.Do("POST", c.B("/units"), map[string]any{"code": "SAK", "coretax_unit_code": "um.0033"}, &sak)
	if sak.CoretaxUnitCode == nil || *sak.CoretaxUnitCode != "UM.0033" {
		t.Fatalf("created: %+v", sak)
	}
	c.Do("PUT", c.B("/units/"+sak.ID), map[string]any{"code": "SAK", "is_archived": true, "coretax_unit_code": nil}, &sak)
	if sak.CoretaxUnitCode != nil || !sak.IsArchived {
		t.Fatalf("updated: %+v", sak)
	}

	var archived, active, all []unitRow
	c.Do("GET", c.B("/units?archived=1"), nil, &archived)
	c.Do("GET", c.B("/units?archived=0"), nil, &active)
	c.Do("GET", c.B("/units"), nil, &all)
	if len(archived) != 1 || archived[0].Code != "SAK" || len(active) != len(all)-1 {
		t.Fatalf("archived filter: %d archived, %d active, %d all", len(archived), len(active), len(all))
	}

	var codes []struct{ Code, Name string }
	c.Do("GET", c.B("/units/coretax-codes"), nil, &codes)
	if len(codes) < 33 || codes[20].Code != "UM.0021" {
		t.Fatalf("coretax unit codes: %d", len(codes))
	}

	var cat struct{ ID string }
	c.Do("POST", c.B("/item-categories"), map[string]any{"name": "Lama"}, &cat)
	c.Do("PUT", c.B("/item-categories/"+cat.ID), map[string]any{"name": "Lama", "is_archived": true}, nil)
	c.Do("POST", c.B("/item-categories"), map[string]any{"name": "Baru"}, nil)
	var cats []struct{ Name string }
	c.Do("GET", c.B("/item-categories?archived=1"), nil, &cats)
	if len(cats) != 1 || cats[0].Name != "Lama" {
		t.Fatalf("archived categories: %+v", cats)
	}
}

func TestItemsListIncludesSecondaryUnits(t *testing.T) {
	c := apitest.New(t)
	var units []unitRow
	c.Do("GET", c.B("/units"), nil, &units)
	id := map[string]string{}
	for _, u := range units {
		id[u.Code] = u.ID
	}
	c.Do("POST", c.B("/items"), map[string]any{"name": "Teh", "unit_id": id["PCS"],
		"units": []map[string]any{{"unit_id": id["BOX"], "factor": "24"}}}, nil)
	c.Do("POST", c.B("/items"), map[string]any{"name": "Gula", "unit_id": id["KG"]}, nil)
	var rows []struct {
		Name  string
		Units []struct {
			UnitCode string `json:"unit_code"`
			Factor   string `json:"factor"`
		} `json:"units"`
	}
	c.Do("GET", c.B("/items"), nil, &rows)
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	for _, r := range rows {
		switch r.Name {
		case "Teh":
			if len(r.Units) != 1 || r.Units[0].UnitCode != "BOX" || r.Units[0].Factor != "24" {
				t.Fatalf("Teh units: %+v", r.Units)
			}
		case "Gula":
			if r.Units == nil || len(r.Units) != 0 {
				t.Fatalf("Gula units: %+v", r.Units)
			}
		}
	}
}
