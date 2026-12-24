package supervisor

import (
	"os"
	"strings"
	"testing"
)

func TestEnv(t *testing.T) {
	for _, k := range []string{"CAS_API_KEY", "PLATFORM_SECRET", "HOST_BOT_TOKEN", "OTHER"} {
		t.Setenv(k, "PRIVATE")
	}
	s := New(Config{Data: t.TempDir(), URL: "http://127.0.0.1:1234/check", Secret: "internal"})
	env := strings.Join(s.Env(42, "child-token"), "\n")
	if strings.Contains(env, "PRIVATE") || !strings.Contains(env, "ANTISPAM_INTERNAL_TOKEN=internal") || !strings.Contains(env, "ANTISPAM_API_URL="+s.URL) {
		t.Fatal("environment isolation")
	}
}
func TestSplitSecret(t *testing.T) {
	f, e := os.CreateTemp(t.TempDir(), "log")
	if e != nil {
		t.Fatal(e)
	}
	w := logWriter{file: f, token: "token-secret"}
	w.Write([]byte("message token-"))
	w.Write([]byte("secret end\n"))
	w.flush()
	w.file.Close()
	v, _ := os.ReadFile(f.Name())
	if string(v) != "message [redacted] end\n" {
		t.Fatal("split secret")
	}
}
