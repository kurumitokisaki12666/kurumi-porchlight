package platform

import (
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLegacyCipher(t *testing.T) {
	c, _ := newCipher("old-encryption-key-test")
	const saved = "v1.oRCvNJiFPqTnhFDJ.vnH_CboLKKB7TseeiOMKoQ.dj7G7-pRpavW"
	if v, e := decrypt(c, saved); v != "old-token" || e != nil {
		t.Fatal("cannot read v1")
	}
	other, _ := newCipher("different-secret-key")
	if _, e := decrypt(other, saved); e == nil {
		t.Fatal("wrong key")
	}
	if _, e := decrypt(c, "v1.x.x.x"); e == nil {
		t.Fatal("invalid value")
	}
}
func TestOldMigration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "platform.db")
	db, _ := sql.Open("sqlite", p)
	_, e := db.Exec(`CREATE TABLE tenants(owner_id INTEGER PRIMARY KEY,bot_id INTEGER UNIQUE,bot_username TEXT,token_enc TEXT,status TEXT,created_at INTEGER,updated_at INTEGER);
 INSERT INTO tenants VALUES(2,3,'bot','cipher','running',1,1),(4,5,'bot2','cipher2','running',2,2);
 CREATE TABLE challenges(user_id INTEGER PRIMARY KEY,answer TEXT,expires_at INTEGER);`)
	if e != nil {
		t.Fatal(e)
	}
	db.Close()
	for range 2 {
		d, e := open(p)
		if e != nil {
			t.Fatal(e)
		}
		if r := d.One("SELECT * FROM tenants WHERE owner_id=4"); r["token_enc"] != "cipher2" || r["clone_no"] != "2" {
			t.Fatal(r)
		}
		d.Close()
	}
}
func TestQuotaAndEncryption(t *testing.T) {
	d, e := open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	c, _ := newCipher("1234567890123456")
	h := &Host{DB: d, cipher: c, max: 1, botID: 1234}
	if h.bind(1, 2, "test", "sample", false) == nil {
		t.Fatal("not verified")
	}
	var wg sync.WaitGroup
	for id := int64(1); id <= 8; id++ {
		d.Run("INSERT INTO users(user_id,created_at,verified_until) VALUES(?,0,?)", id, time.Now().Add(time.Hour).UnixMilli())
		wg.Go(func() { h.bind(id, id+100, "bot", "sample", false) })
	}
	wg.Wait()
	rows := d.Rows("SELECT * FROM tenants")
	if len(rows) != 1 || rows[0]["token_enc"] == "sample" {
		t.Fatal(rows)
	}
	if s, e := decrypt(c, rows[0]["token_enc"]); e != nil || s != "sample" {
		t.Fatal("roundtrip")
	}
}
