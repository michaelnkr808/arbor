package tokens

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/michaelnkr808/arbor/internal/sqlread"
)

const maxOpenCodeSpendSessions = 5000

func OpenCodeSpend(path, dir string, configs ...string) (costs map[string]float64, err error) {
	if dir == "" || !filepath.IsAbs(dir) {
		return nil, errors.New("Arbor doesn't know the agent's folder")
	}
	defer func() {
		if recover() != nil {
			costs, err = nil, errors.New("OpenCode's database could not be read")
		}
	}()
	raw := filepath.Clean(dir)
	real := cleanDir(raw)
	err = sqlread.Read(path, func(db *sqlread.DB) error {
		costs = nil
		t, err := db.Table("session_v2")
		if err != nil {
			return errors.New("OpenCode's database has no sessions table Arbor can read")
		}
		col := map[string]int{}
		for _, name := range []string{"id", "directory", "parent_id", "model", "cost",
			"tokens_input", "tokens_output", "tokens_reasoning", "tokens_cache_read", "tokens_cache_write"} {
			if col[name] = t.Col(name); col[name] < 0 {
				return errors.New("OpenCode's sessions table has no " + name + " column")
			}
		}
		type row struct {
			parent, model, provider, modelID string
			cost                             float64
			used, here                       bool
		}
		rows := map[string]row{}
		realOf := map[string]string{}
		var tooMany bool
		err = t.Rows(false, func(r *sqlread.Row) bool {
			id, _ := r.Text(col["id"])
			if id == "" {
				return true
			}
			got, _ := r.Text(col["directory"])
			here := false
			if got != "" {
				got = filepath.Clean(got)
				if got == raw || got == real {
					here = true
				} else if len(realOf) < maxOpenCodeFolders {
					rr, seen := realOf[got]
					if !seen {
						rr = cleanDir(got)
						realOf[got] = rr
					}
					here = rr == real
				}
			}
			parent, _ := r.Text(col["parent_id"])
			if !here && parent == "" {
				return true
			}
			var x row
			x.parent, x.here = parent, here
			x.cost, _ = r.Float(col["cost"])
			var used int64
			for _, c := range []string{"tokens_input", "tokens_output", "tokens_reasoning", "tokens_cache_read", "tokens_cache_write"} {
				n, _ := r.Int(col[c])
				used += n
			}
			x.used = used > 0
			if m, ok := r.Text(col["model"]); ok {
				var mm openCodeModel
				if json.Unmarshal([]byte(m), &mm) == nil {
					x.model, x.provider, x.modelID = mm.name(), mm.Provider, mm.ID
				}
			}
			rows[id] = x
			if len(rows) > 4*maxOpenCodeSpendSessions {
				tooMany = true
				return false
			}
			return true
		})
		if err != nil {
			return err
		}
		if tooMany {
			return errors.New("OpenCode's database has more sessions than Arbor reads")
		}
		in := map[string]bool{}
		for id, x := range rows {
			if x.here {
				in[id] = true
			}
		}
		for grew := true; grew; {
			grew = false
			for id, x := range rows {
				if !in[id] && x.parent != "" && in[x.parent] {
					in[id], grew = true, true
				}
			}
		}
		if len(in) > maxOpenCodeSpendSessions {
			return errors.New("the folder has more OpenCode sessions than Arbor reads")
		}
		costs = map[string]float64{}
		var prices *openCodePrices
		var pricesErr error
		for id := range in {
			x := rows[id]
			if x.used && x.cost <= 0 {
				model := x.model
				if model == "" {
					return errors.New("OpenCode gives no cost and no model for a session")
				}
				if prices == nil && pricesErr == nil {
					p, err := readOpenCodePrices(db, configs)
					prices, pricesErr = &p, err
				}
				if pricesErr != nil {
					return fmt.Errorf("OpenCode gives no cost for %s, and %s", model, pricesErr.Error())
				}
				if !prices.freeOrLocal(x.provider, x.modelID) {
					return fmt.Errorf("OpenCode gives no cost for %s, and its model list shows it neither free nor local", model)
				}
				continue
			}
			if x.cost > 0 {
				costs[id] = x.cost
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return costs, nil
}
