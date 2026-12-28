package local

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

//go:embed web/dashboard.html
var web embed.FS

func Handler(s *Store, token, addr string, shutdown ...func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		if r.Host != addr {
			http.Error(w, "invalid host", 403)
			return
		}
		if r.URL.Path == "/mcp" {
			s.mcp(w, r, addr)
			return
		}
		auth := subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1
		if r.Method == "POST" {
			if (!auth && r.Header.Get("Origin") != "http://"+addr) || !strings.EqualFold(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "forbidden", 403)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
		}
		reply := func(v any) { w.Header().Set("Content-Type", "application/json"); _ = json.NewEncoder(w).Encode(v) }
		decode := func(v any) bool {
			d := json.NewDecoder(r.Body)
			d.DisallowUnknownFields()
			return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
		}
		mutation := func(err error) {
			switch {
			case err == nil:
				w.WriteHeader(204)
			case errors.Is(err, ErrInvalid):
				http.Error(w, err.Error(), 400)
			case errors.Is(err, ErrConflict):
				http.Error(w, err.Error(), 409)
			default:
				http.Error(w, "save failed", 500)
			}
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			b, _ := web.ReadFile("web/dashboard.html")
			_, _ = w.Write(b)
		case "GET /state":
			reply(s.View())
		case "GET /diagnostics":
			d, err := ReadHookDiagnostics(filepath.Dir(s.path))
			if err != nil {
				http.Error(w, "hook diagnostics unavailable", 500)
				return
			}
			reply(d)
		case "GET /health":
			reply(map[string]string{"status": "ok"})
		case "POST /control/status", "POST /control/stop":
			if !auth {
				http.Error(w, "forbidden", 403)
				return
			}
			if r.URL.Path == "/control/stop" {
				if len(shutdown) == 0 {
					http.Error(w, "shutdown unavailable", 503)
					return
				}
				w.WriteHeader(204)
				go shutdown[0]()
				return
			}
			reply(map[string]string{"status": "ok"})
		case "POST /style":
			var x struct {
				Persona string `json:"persona"`
				Style   string `json:"style"`
			}
			if !decode(&x) {
				http.Error(w, "invalid style", 400)
				return
			}
			mutation(s.SetStyle(x.Persona, x.Style))
		case "POST /persona", "POST /persona/create", "POST /persona/rename", "POST /persona/delete":
			var x struct {
				Persona string `json:"persona"`
				Name    string `json:"name,omitempty"`
			}
			if !decode(&x) {
				http.Error(w, "invalid persona", 400)
				return
			}
			switch r.URL.Path {
			case "/persona":
				mutation(s.SetPersona(x.Persona))
			case "/persona/create":
				mutation(s.CreatePersona(x.Persona))
			case "/persona/rename":
				mutation(s.RenamePersona(x.Persona, x.Name))
			case "/persona/delete":
				mutation(s.DeletePersona(x.Persona))
			}
		case "POST /persona/list":
			if !auth {
				http.Error(w, "forbidden", 403)
				return
			}
			v := s.View()
			reply(struct {
				Persona string            `json:"persona"`
				Styles  map[string]string `json:"styles"`
			}{v.Persona, v.Styles})
		case "POST /hook":
			if !auth {
				http.Error(w, "forbidden", 403)
				return
			}
			var e Event
			if !decode(&e) || !e.Valid() {
				http.Error(w, "invalid event", 400)
				return
			}
			content, err := s.Handle(e)
			if err != nil {
				http.Error(w, "save failed", 500)
				return
			}
			if content == "" {
				reply(map[string]any{})
				return
			}
			reply(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": e.Kind, "additionalContext": content}})
		default:
			http.NotFound(w, r)
		}
	})
}
func Server(s *Store, token, addr string, shutdown ...func()) *http.Server {
	return &http.Server{Addr: addr, Handler: Handler(s, token, addr, shutdown...), ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
}
