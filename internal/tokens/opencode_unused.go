package tokens

import "github.com/michaelnkr808/arbor/internal/sqlread"

func OpenCodeUnused(path, session string) bool {
	unused := false
	err := sqlread.Read(path, func(db *sqlread.DB) error {
		unused = false
		spent, err := openCodeSpent(db, session)
		if err != nil || spent {
			return err
		}
		asked, err := openCodeAsked(db, session)
		unused = err == nil && !asked
		return err
	})
	return err == nil && unused
}

func openCodeSpent(db *sqlread.DB, session string) (bool, error) {
	t, err := db.Table("session_v2")
	if err != nil {
		return false, err
	}
	id, in, out := t.Col("id"), t.Col("tokens_input"), t.Col("tokens_output")
	if id < 0 || in < 0 || out < 0 {
		return false, sqlread.ErrCorrupt
	}
	spent := false
	err = t.Rows(false, func(r *sqlread.Row) bool {
		if got, _ := r.Text(id); got != session {
			return true
		}
		a, _ := r.Int(in)
		b, _ := r.Int(out)
		spent = a+b > 0
		return false
	})
	return spent, err
}

func openCodeAsked(db *sqlread.DB, session string) (bool, error) {
	t, err := db.Table("session_message")
	if err != nil {
		return false, err
	}
	id, typ := t.Col("session_id"), t.Col("type")
	if id < 0 || typ < 0 {
		return false, sqlread.ErrCorrupt
	}
	asked := false
	err = t.Rows(true, func(r *sqlread.Row) bool {
		if got, _ := r.Text(id); got == session {
			what, _ := r.Text(typ)
			asked = what == "user" || what == "assistant"
		}
		return !asked
	})
	return asked, err
}
