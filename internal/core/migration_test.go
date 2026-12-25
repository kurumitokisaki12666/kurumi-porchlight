package core

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddColumnsTwice(t *testing.T) {
	t.Setenv("ENABLE_CAS", "true")
	file := filepath.Join(t.TempDir(), "bot.db")
	db, e := sql.Open("sqlite", file)
	if e != nil {
		t.Fatal(e)
	}
	var old strings.Builder
	for _, line := range strings.Split(schema, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			switch fields[0] {
			case "trusted", "verify_fails", "verify_locked_until", "note", "passed_count", "last_away_notice":
				continue
			}
		}
		old.WriteString(line + "\n")
	}
	legacy := strings.Replace(old.String(), "last_cas_notice  INTEGER NOT NULL DEFAULT 0,", "last_cas_notice  INTEGER NOT NULL DEFAULT 0", 1)
	if _, e = db.Exec(legacy + "INSERT INTO users(id,first_seen,last_seen,cas_checked,cas_bad) VALUES(33,1,2,1,1)"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	for i := 0; i < 2; i++ {
		a, e := Open(Config{File: file})
		if e != nil {
			t.Fatal(e)
		}
		u := a.user(33)
		if u["verify_fails"] != "0" || u["verify_locked_until"] != "0" || u["trusted"] != "0" || u["passed_count"] != "0" || !u.On("cas_bad") || !u.On("cas_checked") || a.One("SELECT count(*) n FROM antispam_cache")["n"] != "0" {
			t.Fatal(u)
		}
		if i == 0 {
			a.Set("antispam_level", "strict")
		} else if a.Setting("antispam_level", "") != "strict" {
			t.Fatal("level not persisted")
		}
		a.Close()
	}
}
