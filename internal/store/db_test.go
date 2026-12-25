package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWALAndAtomicMigration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "nested", "fixture.db")
	db, err := Open(file, "CREATE TABLE IF NOT EXISTS sample(id INTEGER PRIMARY KEY);", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	db.Run("INSERT INTO sample(id) VALUES(42)")
	if db.One("PRAGMA journal_mode")["journal_mode"] != "wal" || db.One("PRAGMA temp_store").Int("temp_store") != 2 {
		t.Fatal("unexpected sqlite settings")
	}
	db.Close()
	info, err := os.Stat(file)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal("database permissions")
	}
	cols := map[string][]string{"sample": {"note TEXT NOT NULL DEFAULT ''"}}
	if d, e := Open(file, "", cols, "INSERT INTO nonexistent VALUES(1)"); e == nil {
		d.Close()
		t.Fatal("failed migration committed")
	}
	db, err = Open(file, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if db.One("SELECT name FROM pragma_table_info('sample') WHERE name='note'") != nil {
		t.Fatal("partial migration")
	}
	db.Close()
	for range 2 {
		db, err = Open(file, "", cols, "")
		if err != nil {
			t.Fatal(err)
		}
		if db.One("SELECT id,note FROM sample").Int("id") != 42 || db.One("PRAGMA integrity_check")["integrity_check"] != "ok" {
			t.Fatal("lost record")
		}
		db.Close()
	}
}
