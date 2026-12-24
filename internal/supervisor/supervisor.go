// Package supervisor owns child processes. Start/Stop are serialized by the host update loop.
package supervisor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Data, URL, Secret            string
	MessageLog, DisableBroadcast bool
	OnError                      func(int64, string)
}
type child struct {
	cancel context.CancelFunc
	done   chan struct{}
}
type Supervisor struct {
	Config
	workers map[int64]child
}

func New(c Config) *Supervisor { return &Supervisor{c, make(map[int64]child)} }
func (s *Supervisor) Dir(id int64) string {
	return filepath.Join(s.Data, "tenants", strconv.FormatInt(id, 10))
}
func (s *Supervisor) Env(id int64, token string) []string {
	var env []string
	for _, k := range []string{"PATH", "SYSTEMROOT", "LANG", "TZ", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	d := s.Dir(id)
	return append(env, "BOT_TOKEN="+token, fmt.Sprintf("ADMIN_ID=%d", id), "DB_PATH="+filepath.Join(d, "bot.db"),
		"ANTISPAM_API_URL="+s.URL, "ANTISPAM_INTERNAL_TOKEN="+s.Secret,
		"MESSAGE_LOG="+strconv.FormatBool(s.MessageLog), "DISABLE_BROADCAST="+strconv.FormatBool(s.DisableBroadcast),
		"TMPDIR="+d, "TMP="+d, "TEMP="+d, "SQLITE_TMPDIR="+d, "GOMEMLIMIT=160MiB")
}
func (s *Supervisor) Start(id int64, token string) error {
	if id <= 0 || s.Secret == "" || s.URL == "" {
		return fmt.Errorf("缺少进程配置")
	}
	s.Stop(id)
	dir := s.Dir(id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.workers[id] = child{cancel, done}
	go func() {
		defer close(done)
		for tries := 0; ctx.Err() == nil; tries++ {
			since := time.Now()
			code := s.run(ctx, exe, id, token)
			if ctx.Err() != nil {
				return
			}
			if time.Since(since) > time.Minute {
				tries = 0
			}
			if code == 41 || tries >= 5 {
				reason := "分身连续启动失败，请检查配置。"
				if code == 41 {
					reason = "分身 Token 已失效，请更换。"
				}
				if s.OnError != nil {
					s.OnError(id, reason)
				}
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After((2 << tries) * time.Second):
			}
		}
	}()
	return nil
}
func (s *Supervisor) run(ctx context.Context, exe string, id int64, token string) int {
	cmd := exec.Command(exe, "--worker")
	cmd.Env = s.Env(id, token)
	cmd.Dir = s.Dir(id)
	file := filepath.Join(cmd.Dir, "tenant.log")
	if stat, e := os.Stat(file); e == nil && stat.Size() >= 5<<20 {
		os.Rename(file, file+".old")
	}
	f, e := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return -1
	}
	writer := &logWriter{file: f, token: token}
	defer func() { writer.flush(); writer.file.Close() }()
	cmd.Stderr = writer
	cmd.Stdout = cmd.Stderr
	pipe, e := cmd.StdinPipe()
	if e != nil {
		return -1
	}
	defer pipe.Close()
	if cmd.Start() != nil {
		return -1
	}
	exit := make(chan int, 1)
	go func() { cmd.Wait(); exit <- cmd.ProcessState.ExitCode() }()
	select {
	case code := <-exit:
		return code
	case <-ctx.Done():
	}
	// EOF also shuts down the child if the parent crashes.
	pipe.Close()
	select {
	case code := <-exit:
		return code
	case <-time.After(6 * time.Second):
		cmd.Process.Kill()
		return <-exit
	}
}

// Line buffering keeps a token split across writes out of the log.
type logWriter struct {
	file        *os.File
	token, line string
	discard     bool
}

func (w *logWriter) flush() {
	if w.line == "" {
		return
	}
	if st, e := w.file.Stat(); e == nil && st.Size()+int64(len(w.line)) > 5<<20 {
		path := w.file.Name()
		w.file.Close()
		os.Rename(path, path+".old")
		f, e := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if e != nil {
			return
		}
		w.file = f
	}
	w.file.WriteString(strings.ReplaceAll(w.line, w.token, "[redacted]"))
	w.line = ""
}
func (w *logWriter) Write(p []byte) (int, error) {
	rest := string(p)
	for rest != "" {
		line, tail, complete := strings.Cut(rest, "\n")
		if len(line)+len(w.line) > 16384 {
			w.discard = true
			w.line = ""
		}
		if !w.discard {
			w.line += line
		}
		if complete {
			if w.discard {
				w.line = "[长日志已省略]"
			}
			w.line += "\n"
			w.flush()
			w.discard = false
		}
		rest = tail
	}
	return len(p), nil
}
func (s *Supervisor) Stop(id int64) {
	if c, ok := s.workers[id]; ok {
		c.cancel()
		<-c.done
		delete(s.workers, id)
	}
}
func (s *Supervisor) Close() {
	var wg sync.WaitGroup
	for _, c := range s.workers {
		c.cancel()
		wg.Go(func() { <-c.done })
	}
	wg.Wait()
	clear(s.workers)
}
