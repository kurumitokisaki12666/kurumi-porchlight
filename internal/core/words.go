package core

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"porchlight/internal/tg"
	"slices"
	"strings"
)

var DefaultBlockwords = func() []string {
	var result []string
	for _, g := range WordGroups {
		for _, w := range g.Words {
			if !slices.Contains(result, w) {
				result = append(result, w)
			}
		}
	}
	return result
}()

func groupIDs() []string {
	ids := []string{}
	for _, g := range WordGroups {
		ids = append(ids, g.ID)
	}
	return ids
}
func encodeList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(items)
	return string(b)
}
func (a *App) listSetting(key string) []string {
	var result []string
	if err := json.Unmarshal([]byte(a.Setting(key, "[]")), &result); err != nil {
		panic(err)
	}
	return result
}

// Only legacy seeded databases mix preset and custom rows. Never subtract
// words from the custom table when a group is toggled.
func (a *App) migrateWords() error {
	tx, err := a.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var migrated, seeded bool
	if err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM settings WHERE key='word_groups_migrated' AND value='1'),
 EXISTS(SELECT 1 FROM settings WHERE key='words_seeded' AND value='1')`).Scan(&migrated, &seeded); err != nil {
		return err
	}
	if migrated {
		return nil
	}
	enabled := groupIDs()
	disabled := []string{}
	if seeded {
		for _, word := range DefaultBlockwords {
			r, e := tx.Exec("DELETE FROM blockwords WHERE word=?", word)
			if e != nil {
				return e
			}
			n, e := r.RowsAffected()
			if e != nil {
				return e
			}
			if n == 0 {
				disabled = append(disabled, word)
			}
		}
	} else if !a.Seed {
		enabled = nil
	}
	if err = saveGroups(tx, enabled, disabled); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO settings VALUES('word_groups_migrated','1')"); err != nil {
		return err
	}
	return tx.Commit()
}
func saveGroups(tx *sql.Tx, on, excluded []string) error {
	_, err := tx.Exec("INSERT OR REPLACE INTO settings VALUES('enabled_word_groups',?),('disabled_preset_words',?)", encodeList(on), encodeList(excluded))
	return err
}
func (a *App) GetEnabledWordGroups() []string { return a.listSetting("enabled_word_groups") }
func (a *App) reloadWordsCache() {
	on, excluded := a.GetEnabledWordGroups(), a.listSetting("disabled_preset_words")
	seen := map[string]bool{}
	a.wordsCache = nil
	a.compactWords = nil
	add := func(w string) {
		if w != "" && !seen[w] {
			a.wordsCache = append(a.wordsCache, w)
			a.compactWords = append(a.compactWords, latin.MatchString(w))
			seen[w] = true
		}
	}
	for _, g := range WordGroups {
		if slices.Contains(on, g.ID) {
			for _, w := range g.Words {
				if !slices.Contains(excluded, w) {
					add(w)
				}
			}
		}
	}
	for _, r := range a.Rows("SELECT word FROM blockwords ORDER BY id") {
		add(normalize(r["word"]))
	}
}
func (a *App) setGroups(ids []string) {
	a.Set("enabled_word_groups", encodeList(ids))
	a.reloadWordsCache()
}
func (a *App) ToggleWordGroup(id string) {
	if !slices.Contains(groupIDs(), id) {
		return
	}
	ids := a.GetEnabledWordGroups()
	if i := slices.Index(ids, id); i >= 0 {
		ids = slices.Delete(ids, i, i+1)
	} else {
		ids = append(ids, id)
	}
	a.setGroups(ids)
}
func (a *App) ResetWordGroups() {
	tx, e := a.Begin()
	if e != nil {
		panic(e)
	}
	defer tx.Rollback()
	if e = saveGroups(tx, groupIDs(), nil); e != nil {
		panic(e)
	}
	if e = tx.Commit(); e != nil {
		panic(e)
	}
	a.reloadWordsCache()
}
func (a *App) DisablePresetWord(w string) bool {
	w = normalize(strings.TrimSpace(w))
	if !slices.Contains(DefaultBlockwords, w) {
		return false
	}
	excluded := a.listSetting("disabled_preset_words")
	if !slices.Contains(excluded, w) {
		a.Set("disabled_preset_words", encodeList(append(excluded, w)))
		a.reloadWordsCache()
	}
	return true
}

type GroupStat struct {
	ID, Label string
	Count     int
	Enabled   bool
}

func (a *App) GetWordGroupStats() []GroupStat {
	ids := a.GetEnabledWordGroups()
	var out []GroupStat
	for _, g := range WordGroups {
		out = append(out, GroupStat{g.ID, g.Label, len(g.Words), slices.Contains(ids, g.ID)})
	}
	return out
}
func (a *App) wordCommand(api tg.API, cmd, arg string) {
	arg = strings.TrimSpace(normalize(arg))
	if arg == "" {
		api.Send(a.Owner, "请在命令后填写词条。", nil)
		return
	}
	items := strings.Fields(arg)
	if slices.Contains(DefaultBlockwords, arg) {
		items = []string{arg}
	}
	excluded := 0
	for _, w := range items {
		if cmd == "/addword" {
			a.Run("INSERT OR IGNORE INTO blockwords(word) VALUES(?)", w)
		} else if a.DisablePresetWord(w) {
			excluded++
		} else {
			a.Run("DELETE FROM blockwords WHERE word=?", w)
		}
	}
	a.reloadWordsCache()
	if excluded > 0 {
		api.Send(a.Owner, fmt.Sprintf("已排除 %d 个预设词。同名自定义词仍独立生效，可在列表移除。", excluded), nil)
	}
	a.wordPanel(api, 0, 0)
}
func (a *App) wordPanel(api tg.API, mid, page int) {
	on := a.GetEnabledWordGroups()
	keys := tg.Keys{{tg.B(fmt.Sprintf("📂 预设词组（已开 %d/%d）", len(on), len(WordGroups)), "bw:groups")}}
	rows := a.Rows("SELECT id,word FROM blockwords ORDER BY id")
	var entries []tg.Button
	for _, r := range rows {
		entries = append(entries, tg.B("移除自定义 "+tg.Clip(r["word"], 30), "remove:words:"+r["id"]))
	}
	excluded := a.listSetting("disabled_preset_words")
	for _, g := range WordGroups {
		if !slices.Contains(on, g.ID) {
			continue
		}
		for _, w := range g.Words {
			if !slices.Contains(excluded, w) {
				entries = append(entries, tg.B("排除 "+w, "bw:exclude:"+w))
			}
		}
	}
	pages := max(1, (len(entries)+7)/8)
	page = max(0, min(page, pages-1))
	for _, b := range entries[8*page : min(len(entries), 8*page+8)] {
		keys = append(keys, []tg.Button{b})
	}
	nav := []tg.Button{}
	if page > 0 {
		nav = append(nav, tg.B("上一页", fmt.Sprintf("words:%d", page-1)))
	}
	if page+1 < pages {
		nav = append(nav, tg.B("下一页", fmt.Sprintf("words:%d", page+1)))
	}
	if len(nav) > 0 {
		keys = append(keys, nav)
	}
	keys = append(keys, []tg.Button{tg.B("添加自定义词", "input:addword"), tg.B("重置预设词组", "bw:reset")})
	text := fmt.Sprintf("🗒️ 屏蔽词 · 第 %d/%d 页\n生效 %d 个 · 自定义 %d 个 · 已排除预设 %d 个", page+1, pages, len(a.wordsCache), len(rows), len(excluded))
	if mid > 0 {
		api.Edit(a.Owner, mid, text, keys)
	} else {
		api.Send(a.Owner, text, keys)
	}
}
func (a *App) groupPanel(api tg.API, mid int, v string) {
	action, id, _ := strings.Cut(v, ":")
	switch action {
	case "grp":
		a.ToggleWordGroup(id)
	case "all":
		a.setGroups(groupIDs())
	case "none":
		a.setGroups(nil)
	case "reset":
		a.ResetWordGroups()
		a.wordPanel(api, mid, 0)
		return
	case "exclude":
		a.DisablePresetWord(id)
		a.wordPanel(api, mid, 0)
		return
	case "show":
		a.wordPanel(api, mid, 0)
		return
	}
	var kb tg.Keys
	for i, g := range a.GetWordGroupStats() {
		if i%2 == 0 {
			kb = append(kb, []tg.Button{})
		}
		mark := "⬜"
		if g.Enabled {
			mark = "✅"
		}
		kb[i/2] = append(kb[i/2], tg.B(fmt.Sprintf("%s %s (%d)", mark, g.Label, g.Count), "bw:grp:"+g.ID))
	}
	kb = append(kb, []tg.Button{tg.B("全部开启", "bw:all"), tg.B("全部关闭", "bw:none")}, []tg.Button{tg.B("返回屏蔽词", "bw:show")})
	api.Edit(a.Owner, mid, fmt.Sprintf("📂 预设词组 · 共 %d 词\n切换不影响自定义词与已排除的预设词。", len(DefaultBlockwords)), kb)
}
