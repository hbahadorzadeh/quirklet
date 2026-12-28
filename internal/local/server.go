package local

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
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
		if r.URL.Path == "/mcp" || r.URL.Path == "/mcp/memory" {
			s.mcp(w, r, addr, r.URL.Path == "/mcp/memory")
			return
		}
		// Browsers always send Origin on POST; a foreign page is never accepted.
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+addr {
			http.Error(w, "forbidden", 403)
			return
		}
		// Only the static page is public. Every read and mutation requires the
		// bearer token: loopback is reachable by every local process and OS user,
		// and an Origin header is trivially forged outside a browser.
		auth := subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1
		if !(r.Method == "GET" && (r.URL.Path == "/" || r.URL.Path == "/health")) && !auth {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized; open the dashboard with quirklet dashboard", 401)
			return
		}
		if r.Method == "POST" {
			if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
				http.Error(w, "invalid content type", 415)
				return
			}
			limit := int64(4096)
			if r.URL.Path == "/hook" {
				limit = 128 << 10 // prompt term digests
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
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
			case errors.Is(err, ErrNotFound):
				http.Error(w, err.Error(), 404)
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
			v := s.View()
			reply(struct {
				Persona string            `json:"persona"`
				Styles  map[string]string `json:"styles"`
			}{v.Persona, v.Styles})
		case "POST /prefs/list":
			var x struct {
				Persona string `json:"persona"`
			}
			if !decode(&x) {
				http.Error(w, "invalid request", 400)
				return
			}
			name, prefs, err := s.Preferences(x.Persona)
			if err != nil {
				mutation(err)
				return
			}
			reply(map[string]any{"persona": name, "prefs": prefs})
		case "POST /prefs/add":
			var x struct {
				Persona string `json:"persona"`
				Source  string `json:"source"`
				PreferenceInput
			}
			if !decode(&x) || (x.Source != "cli" && x.Source != "dashboard") {
				http.Error(w, "invalid preference", 400)
				return
			}
			p, err := s.AddPreference(x.Persona, x.PreferenceInput, x.Source)
			if err != nil {
				mutation(err)
				return
			}
			reply(p)
		case "POST /prefs/delete", "POST /prefs/approve":
			var x struct {
				Persona string `json:"persona"`
				ID      string `json:"id"`
			}
			if !decode(&x) {
				http.Error(w, "invalid request", 400)
				return
			}
			if r.URL.Path == "/prefs/delete" {
				mutation(s.DeletePreference(x.Persona, x.ID))
			} else {
				mutation(s.ApprovePreference(x.Persona, x.ID))
			}
		case "POST /writer/status", "POST /writer/reset":
			var x struct {
				Persona string `json:"persona"`
			}
			if !decode(&x) {
				http.Error(w, "invalid request", 400)
				return
			}
			if r.URL.Path == "/writer/reset" {
				mutation(s.ResetWriter(x.Persona))
				return
			}
			st, err := s.WriterStatus(x.Persona)
			if err != nil {
				mutation(err)
				return
			}
			reply(st)
		case "POST /writer/mode":
			var x struct {
				Mode string `json:"mode"`
			}
			if !decode(&x) {
				http.Error(w, "invalid request", 400)
				return
			}
			mutation(s.SetWriterMode(x.Mode))
		case "POST /hook":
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
