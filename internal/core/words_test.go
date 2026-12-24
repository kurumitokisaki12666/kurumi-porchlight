package core

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWordMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	db, e := sql.Open("sqlite", path)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(schema + `INSERT INTO settings VALUES('words_seeded','1');
 INSERT INTO blockwords(word) VALUES('私人词'),('usdt'),('博彩');`); e != nil {
		t.Fatal(e)
	}
	db.Close()
	for i := 0; i < 2; i++ {
		a, e := Open(Config{File: path, Seed: true})
		if e != nil {
			t.Fatal(e)
		}
		if len(WordGroups) != 8 || len(DefaultBlockwords) != 359 || len(a.listSetting("disabled_preset_words")) != 357 || a.Setting("word_groups_migrated", "") != "1" {
			t.Fatal("migration")
		}
		if i == 0 {
			if !slices.Equal(a.wordsCache, []string{"usdt", "博彩", "私人词"}) || len(a.Rows("SELECT * FROM blockwords")) != 1 {
				t.Fatal(a.wordsCache)
			}
			a.Run("INSERT INTO blockwords(word) VALUES('usdt')")
			a.ToggleWordGroup("crypto")
		}
		if !slices.Contains(a.wordsCache, "usdt") || slices.Contains(a.wordsCache, "兼职") || len(a.Rows("SELECT * FROM blockwords")) != 2 {
			t.Fatal(a.wordsCache)
		}
		a.Close()
	}
}
func TestGroupOverlapAndExclusion(t *testing.T) {
	f := fixtureFor(t)
	f.send(100, "/words")
	f.click(100, "bw:groups")
	if !strings.Contains(f.all(), "已开 8/8") || !strings.Contains(f.all(), "bw:grp:english") {
		t.Fatal(f.all())
	}
	f.send(100, "/addword ＵＳＤＴ")
	f.click(100, "bw:grp:crypto")
	if !slices.Contains(f.wordsCache, "usdt") || slices.Contains(f.wordsCache, "币圈") {
		t.Fatal("overlap")
	}
	f.send(100, "/delword 博彩")
	f.send(100, "/delword free money")
	f.click(100, "bw:none")
	if !slices.Equal(f.wordsCache, []string{"usdt"}) {
		t.Fatal(f.wordsCache)
	}
	f.click(100, "bw:all")
	if slices.Contains(f.wordsCache, "博彩") || slices.Contains(f.wordsCache, "free money") || !strings.Contains(f.all(), "已排除 1 个") {
		t.Fatal("excluded preset restored")
	}
	f.click(100, "bw:reset")
	if len(f.wordsCache) != 359 || f.One("SELECT word FROM blockwords")["word"] != "usdt" {
		t.Fatal("reset")
	}
}
func TestWordMatching(t *testing.T) {
	f := fixtureFor(t)
	f.Set("antispam_level", "off")
	f.Set("autoban_on", 0)
	f.send(7, "你好")
	f.click(7, "vf:ok")
	for _, s := range []string{"ＵＳＤＴ", "u\u200bsd\uFEFFt", "U.s-d t"} {
		if !f.filtered(f.api, f.user(7), s) {
			t.Fatal(s)
		}
	}
	f.ToggleWordGroup("crypto")
	if f.filtered(f.api, f.user(7), "U.s-d t") {
		t.Fatal("stale cache")
	}
}
