package antispam

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"time"
)

type Service struct {
	URL, Token string
	server     *http.Server
}

func Serve(client *Client) (*Service, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Service{URL: "http://" + ln.Addr().String() + "/check", Token: rand.Text()}
	s.server = &http.Server{ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 4096, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1 {
			w.WriteHeader(401)
			return
		}
		id, e := strconv.ParseInt(r.URL.Query().Get("user_id"), 10, 64)
		if r.Method != "GET" || r.URL.Path != "/check" || e != nil || id <= 0 {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// Reserve part of the worker deadline to return the other source's result.
		ctx, cancel := context.WithTimeout(r.Context(), Timeout-250*time.Millisecond)
		defer cancel()
		json.NewEncoder(w).Encode(client.Check(ctx, id))
	})}
	go s.server.Serve(ln)
	return s, nil
}
func (s *Service) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if s.server.Shutdown(ctx) != nil {
		s.server.Close()
	}
}
