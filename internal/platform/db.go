package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"porchlight/internal/store"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

func open(file string) (*store.DB, error) {
	return store.Open(file, schema, map[string][]string{"challenges": {"kind TEXT NOT NULL DEFAULT 'math'"}, "tenants": {"clone_no INTEGER"}}, `
 WITH missing AS MATERIALIZED (SELECT owner_id,row_number() OVER (ORDER BY created_at,owner_id) n FROM tenants WHERE clone_no IS NULL),
 base AS MATERIALIZED (SELECT coalesce(max(clone_no),0) n FROM tenants)
 UPDATE tenants SET clone_no=(SELECT n FROM base)+(SELECT n FROM missing WHERE missing.owner_id=tenants.owner_id) WHERE clone_no IS NULL;
 CREATE UNIQUE INDEX IF NOT EXISTS idx_tenants_clone_no ON tenants(clone_no);`)
}
func newCipher(secret string) (cipher.AEAD, error) {
	if len([]rune(secret)) < 16 {
		return nil, errors.New("PLATFORM_SECRET 至少需要 16 个字符")
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// v1.<iv>.<tag>.<ciphertext> uses unpadded base64url, as in the original database.
func encrypt(c cipher.AEAD, token string) string {
	iv := make([]byte, c.NonceSize())
	rand.Read(iv)
	sealed := c.Seal(nil, iv, []byte(token), nil)
	n := len(sealed) - c.Overhead()
	enc := base64.RawURLEncoding.EncodeToString
	return "v1." + enc(iv) + "." + enc(sealed[n:]) + "." + enc(sealed[:n])
}
func decrypt(c cipher.AEAD, v string) (string, error) {
	p := strings.Split(v, ".")
	bad := errors.New("密文无效")
	if len(p) != 4 || p[0] != "v1" {
		return "", bad
	}
	var parts [3][]byte
	for i, s := range p[1:] {
		x, e := base64.RawURLEncoding.DecodeString(s)
		if e != nil {
			return "", bad
		}
		parts[i] = x
	}
	if len(parts[0]) != c.NonceSize() || len(parts[1]) != c.Overhead() {
		return "", bad
	}
	plain, e := c.Open(nil, parts[0], append(parts[2], parts[1]...), nil)
	return string(plain), e
}
func (h *Host) bind(owner, botID int64, name, token string, replace bool) error {
	tx, e := h.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	var n, existing, taken, allowed int
	e = tx.QueryRow(`SELECT count(*),count(*) FILTER(WHERE owner_id=?),count(*) FILTER(WHERE bot_id=? AND owner_id!=?),
 EXISTS(SELECT 1 FROM users WHERE user_id=? AND banned=0 AND verified_until>?) FROM tenants`, owner, botID, owner, owner, now).Scan(&n, &existing, &taken, &allowed)
	if e != nil {
		return e
	}
	if allowed == 0 {
		return errors.New("请先验证")
	}
	if existing > 0 && !replace {
		return errors.New("已有分身")
	}
	if existing == 0 && n >= h.max {
		return errors.New("名额已满")
	}
	if taken > 0 || botID == h.botID {
		return errors.New("不能重复绑定")
	}
	_, e = tx.Exec(`INSERT INTO tenants(owner_id,bot_id,bot_username,token_enc,status,clone_no,created_at,updated_at)
 VALUES(?,?,?,?,'running',(SELECT coalesce(max(clone_no),0)+1 FROM tenants),?,?)
 ON CONFLICT(owner_id) DO UPDATE SET bot_id=excluded.bot_id,bot_username=excluded.bot_username,token_enc=excluded.token_enc,status='running',updated_at=excluded.updated_at`, owner, botID, name, encrypt(h.cipher, token), now, now)
	if e != nil {
		return e
	}
	return tx.Commit()
}

// Check existing bindings before any status writes. One damaged row must not
// prevent the remaining bots from starting with the correct secret.
func acceptsKey(db *store.DB, key cipher.AEAD) bool {
	rows := db.Rows("SELECT token_enc FROM tenants")
	for _, r := range rows {
		if _, err := decrypt(key, r["token_enc"]); err == nil {
			return true
		}
	}
	return len(rows) == 0
}
