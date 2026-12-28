package local

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quirklet/quirklet/internal/writer"
)

const Address = "127.0.0.1:8741"
const maxHits = 500

const maxPersonas = 64
const stateVersion = 3

var personaName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)
var ErrInvalid = errors.New("invalid persona or preference")
var ErrConflict = errors.New("persona already exists or is the last persona")

// Reserved so that "quirklet persona <subcommand>" is never ambiguous.
var reservedPersonas = map[string]bool{"list": true, "create": true, "use": true, "rename": true, "delete": true}

func ValidPersona(p string) bool { return personaName.MatchString(p) }
func validNewPersona(p string) bool {
	return ValidPersona(p) && !reservedPersonas[strings.ToLower(p)]
}
func ValidStyle(s string) bool { return s == "none" || namingOption(s) >= 0 }

func Home() (string, error) {
	if p := os.Getenv("QUIRKLET_HOME"); p != "" {
		return filepath.Abs(p)
	}
	h, e := os.UserHomeDir()
	return filepath.Join(h, ".quirklet"), e
}
func Atomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".quirklet-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err == nil {
		defer d.Close()
		_ = d.Sync()
	}
	return nil
}
func Token(home string) (string, error)    { return tokenAt(home, "token") }
func MCPToken(home string) (string, error) { return tokenAt(home, "mcp-token") }
func tokenAt(home, name string) (string, error) {
	path := filepath.Join(home, name)
	b, e := os.ReadFile(path)
	if e == nil {
		if len(b) != 64 {
			return "", errors.New("invalid token")
		}
		return string(b), nil
	}
	if !os.IsNotExist(e) {
		return "", e
	}
	var r [32]byte
	if _, e = rand.Read(r[:]); e != nil {
		return "", e
	}
	token := hex.EncodeToString(r[:])
	if e = os.MkdirAll(home, 0700); e != nil {
		return "", e
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "", e
	}
	defer f.Close()
	if _, e = f.WriteString(token); e != nil {
		return "", e
	}
	return token, f.Sync()
}

type Hit struct {
	Host     string    `json:"host"`
	Persona  string    `json:"persona"`
	Event    string    `json:"event"`
	Source   string    `json:"source"`
	Hint     bool      `json:"hint"`
	N        int       `json:"n,omitempty"`
	Inferred bool      `json:"inferred,omitempty"`
	MS       float64   `json:"ms"`
	At       time.Time `json:"at"`
}
type State struct {
	Version int                     `json:"version"`
	Persona string                  `json:"persona"`
	Styles  map[string]string       `json:"styles"`
	Prefs   map[string][]Preference `json:"prefs"`
	// Learned memory matrix per persona for the cache-key naming family.
	Writer     map[string]*FamilyMemory `json:"writer,omitempty"`
	WriterMode string                   `json:"writer_mode,omitempty"`
	Counts     map[string]int           `json:"counts"`
	Hits       []Hit                    `json:"hits"`
	Active     map[string]int64         `json:"active"`
}
type Store struct {
	model *writer.Model // nil: writer unavailable, events are still recorded
	mu    sync.Mutex
	path  string
	s     State
}

func Open(home string) (*Store, error) {
	p := filepath.Join(home, "state.json")
	s := State{Version: stateVersion, Persona: "default", Styles: map[string]string{"default": "none"}, Prefs: map[string][]Preference{}, Writer: map[string]*FamilyMemory{}, Counts: map[string]int{}, Hits: []Hit{}, Active: map[string]int64{}}
	b, e := os.ReadFile(p)
	if e == nil {
		s = State{}
		if e = json.Unmarshal(b, &s); e != nil {
			return nil, e
		}
		// Preserve existing pilot profiles and preferences on upgrade. Fresh
		// installations have only the unconfigured default persona.
		if s.Version < 1 || s.Version > stateVersion || len(s.Styles) == 0 || len(s.Styles) > maxPersonas || s.Counts == nil || s.Active == nil {
			return nil, errors.New("unsupported or invalid state")
		}
		if _, ok := s.Styles[s.Persona]; !ok {
			return nil, errors.New("invalid active persona")
		}
		for name, style := range s.Styles {
			if !ValidPersona(name) || !ValidStyle(style) {
				return nil, errors.New("invalid persona state")
			}
		}
		if s.Writer == nil {
			s.Writer = map[string]*FamilyMemory{}
		}
		if s.WriterMode != "" && s.WriterMode != WriterOn && s.WriterMode != WriterShadow && s.WriterMode != WriterOff {
			return nil, errors.New("invalid writer mode")
		}
		for name, f := range s.Writer {
			if _, ok := s.Styles[name]; !ok || f == nil || len(f.Events) > maxWriterEvents {
				return nil, errors.New("invalid writer state")
			}
			for _, e := range f.Events {
				if !e.valid() {
					return nil, errors.New("invalid writer state")
				}
			}
			if f.Events == nil {
				f.Events = []WriterEvent{}
			}
		}
		if s.Prefs == nil {
			s.Prefs = map[string][]Preference{}
		}
		for name, list := range s.Prefs {
			if _, ok := s.Styles[name]; !ok || len(list) > maxPrefs {
				return nil, errors.New("invalid preference state")
			}
			for _, p := range list {
				if p.validate() != nil {
					return nil, errors.New("invalid preference state")
				}
			}
		}
		s.Version = stateVersion
		if s.Hits == nil {
			s.Hits = []Hit{}
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	return &Store{path: p, s: s}, nil
}
func (s *Store) update(fn func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, e := json.Marshal(s.s)
	if e != nil {
		return e
	}
	var next State
	if e = json.Unmarshal(b, &next); e != nil {
		return e
	}
	if e = fn(&next); e != nil {
		return e
	}
	b, e = json.Marshal(next)
	if e != nil {
		return e
	}
	if e = Atomic(s.path, b, 0600); e != nil {
		return e
	}
	s.s = next
	return nil
}
func (s *Store) View() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(s.s)
	var v State
	_ = json.Unmarshal(b, &v)
	v.Active = nil
	return v
}
func clearActive(v *State, name string) {
	for key := range v.Active {
		parts := strings.SplitN(key, ":", 3)
		if len(parts) == 3 && parts[1] == name {
			delete(v.Active, key)
		}
	}
}
func (s *Store) SetStyle(p, style string) error {
	if !ValidPersona(p) || !ValidStyle(style) {
		return ErrInvalid
	}
	return s.update(func(v *State) error {
		if _, ok := v.Styles[p]; !ok {
			return ErrInvalid
		}
		v.Styles[p] = style
		if o := namingOption(style); o >= 0 {
			// The owner's explicit default is a lasting declaration.
			if err := s.record(v, p, WriterEvent{Kind: "declare", Option: o, Scope: 1}); err != nil {
				return err
			}
		}
		clearActive(v, p)
		return nil
	})
}
func (s *Store) SetPersona(p string) error {
	return s.update(func(v *State) error {
		if _, ok := v.Styles[p]; !ok {
			return ErrInvalid
		}
		v.Persona = p
		return nil
	})
}
func (s *Store) CreatePersona(p string) error {
	if !validNewPersona(p) {
		return ErrInvalid
	}
	return s.update(func(v *State) error {
		if _, exists := v.Styles[p]; exists || len(v.Styles) >= maxPersonas {
			return ErrConflict
		}
		v.Styles[p] = "none"
		return nil
	})
}
func (s *Store) RenamePersona(old, name string) error {
	if !validNewPersona(name) && old != name {
		return ErrInvalid
	}
	return s.update(func(v *State) error {
		style, ok := v.Styles[old]
		if !ok {
			return ErrInvalid
		}
		if old == name {
			return nil
		}
		if _, exists := v.Styles[name]; exists {
			return ErrConflict
		}
		delete(v.Styles, old)
		v.Styles[name] = style
		if prefs, ok := v.Prefs[old]; ok {
			delete(v.Prefs, old)
			v.Prefs[name] = prefs
		}
		if f, ok := v.Writer[old]; ok {
			delete(v.Writer, old)
			v.Writer[name] = f
		}
		if count, ok := v.Counts[old]; ok {
			delete(v.Counts, old)
			v.Counts[name] = count
		}
		for i := range v.Hits {
			if v.Hits[i].Persona == old {
				v.Hits[i].Persona = name
			}
		}
		clearActive(v, old)
		if v.Persona == old {
			v.Persona = name
		}
		return nil
	})
}
func (s *Store) DeletePersona(p string) error {
	return s.update(func(v *State) error {
		if _, ok := v.Styles[p]; !ok {
			return ErrInvalid
		}
		if len(v.Styles) == 1 {
			return ErrConflict
		}
		delete(v.Styles, p)
		delete(v.Prefs, p)
		delete(v.Writer, p)
		delete(v.Counts, p)
		clearActive(v, p)
		hits := make([]Hit, 0, len(v.Hits))
		for _, h := range v.Hits {
			if h.Persona != p {
				hits = append(hits, h)
			}
		}
		v.Hits = hits
		if v.Persona == p {
			if _, ok := v.Styles["default"]; ok {
				v.Persona = "default"
			} else {
				names := make([]string, 0, len(v.Styles))
				for n := range v.Styles {
					names = append(names, n)
				}
				sort.Strings(names)
				v.Persona = names[0]
			}
		}
		return nil
	})
}

type Event struct {
	Host     string   `json:"host"`
	Kind     string   `json:"kind"`
	Source   string   `json:"source"`
	Slot     string   `json:"slot"`
	Relevant bool     `json:"relevant"`
	Override bool     `json:"override"`
	Terms    []string `json:"terms,omitempty"`
	Dirs     []string `json:"dirs,omitempty"`
	Style    string   `json:"style,omitempty"` // the one naming style the prompt explicitly asks for
}

func validDigests(list []string, max int) bool {
	if len(list) > max {
		return false
	}
	for _, d := range list {
		if len(d) != digestChars {
			return false
		}
		if _, err := hex.DecodeString(d); err != nil {
			return false
		}
	}
	return true
}

func (e Event) Valid() bool {
	if e.Host != "codex" && e.Host != "claude" {
		return false
	}
	if e.Kind != "SessionStart" && e.Kind != "UserPromptSubmit" {
		return false
	}
	if e.Slot != "" {
		if len(e.Slot) != 64 {
			return false
		}
		if _, err := hex.DecodeString(e.Slot); err != nil {
			return false
		}
	}
	if e.Style != "" && namingOption(e.Style) < 0 {
		return false
	}
	if !validDigests(e.Terms, maxTerms) || !validDigests(e.Dirs, maxDirs) || (e.Kind == "SessionStart" && len(e.Terms) > 0) {
		return false
	}
	switch e.Source {
	case "", "startup", "compact", "resume", "clear", "fork":
		return true
	}
	return false
}

const (
	maxDelivered      = 6
	maxDeliveredChars = 1500
	activeFor         = 30 * time.Minute
)

func set(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, x := range list {
		m[x] = true
	}
	return m
}

// Handle records one hook event and returns the context to add, if any.
//
// SessionStart delivers general preferences (no triggers). UserPromptSubmit
// delivers preferences whose trigger appears in the prompt, plus the legacy
// cache-key naming hint. After compaction, preferences delivered in the last
// 30 minutes of that session are restored. Pending and expired preferences,
// and preferences scoped to another project, are never delivered.
func (s *Store) Handle(e Event) (string, error) {
	if !e.Valid() {
		return "", errors.New("invalid event")
	}
	start := time.Now()
	content, delivered := "", 0
	err := s.update(func(v *State) error {
		p := v.Persona
		slot := e.Host + ":" + p + ":" + e.Slot
		now := time.Now()
		for k, t := range v.Active {
			if t <= now.Unix() {
				delete(v.Active, k)
			}
		}
		pruneExpired(v, now)
		dirs, terms := set(e.Dirs), set(e.Terms)
		var lines []string
		chars := 0
		add := func(line string) bool {
			if len(lines) >= maxDelivered || chars+len(line) > maxDeliveredChars {
				return false
			}
			lines = append(lines, line)
			chars += len(line)
			return true
		}
		// Naming hint: an explicit default wins; otherwise the learned matrix
		// may suggest a style once it is confident.
		style, inferred := v.Styles[p], false
		if style == "none" {
			style = s.inferredStyle(v, p)
			inferred = style != ""
		}
		hint := ""
		switch {
		case inferred:
			hint = "For cache keys, this user has repeatedly chosen " + style + " naming (learned by Quirklet; tentative)."
		case style != "" && style != "none":
			hint = "For cache keys, use " + style + " naming."
		}
		relevant := hint != "" && e.Relevant && !e.Override
		restoring := e.Kind == "SessionStart" && e.Source == "compact" && e.Slot != ""
		suggestedKey := func(o int) string { return slot + ":style:" + strconv.Itoa(o) }
		if e.Kind == "SessionStart" {
			if e.Source == "clear" {
				clearSlot(v, slot)
			}
			if e.Source == "startup" || e.Source == "clear" {
				// A new task: the writer's temporary memory ends here.
				if err := s.record(v, p, WriterEvent{Kind: "reset"}); err != nil {
					return err
				}
			}
			if restoring && hint != "" && v.Active[slot] > now.Unix() {
				add(hint)
			}
		} else {
			v.Counts[p]++
			// Learn from an explicit naming request about cache keys. Overriding
			// a style Quirklet suggested in this session counts against it.
			if chosen := namingOption(e.Style); e.Relevant && chosen >= 0 {
				for o := range NamingOptions {
					if o != chosen && e.Slot != "" && v.Active[suggestedKey(o)] > now.Unix() {
						if err := s.record(v, p, WriterEvent{Kind: "observe", Option: o, Reward: rewardRejected}); err != nil {
							return err
						}
					}
				}
				if err := s.record(v, p, WriterEvent{Kind: "observe", Option: chosen, Reward: rewardChosen}); err != nil {
					return err
				}
			}
			if e.Slot != "" {
				clearSlot(v, slot)
				if relevant && len(v.Active) < 1000 {
					v.Active[slot] = now.Add(activeFor).Unix()
					v.Active[suggestedKey(namingOption(style))] = now.Add(activeFor).Unix()
				}
			}
			if relevant {
				add(hint)
			}
		}
		for _, pref := range v.Prefs[p] {
			if pref.Pending || (pref.Project != "" && !dirs[DirDigest(pref.Project)]) {
				continue
			}
			key := slot + ":" + pref.ID
			wanted := false
			if len(pref.Triggers) == 0 {
				wanted = e.Kind == "SessionStart"
			} else if e.Kind == "UserPromptSubmit" {
				for _, t := range pref.Triggers {
					if terms[TermDigest(t)] {
						wanted = true
						break
					}
				}
			} else if restoring {
				wanted = v.Active[key] > now.Unix()
			}
			if wanted && add(pref.Text) && e.Kind == "UserPromptSubmit" && len(pref.Triggers) > 0 && e.Slot != "" && len(v.Active) < 1000 {
				v.Active[key] = now.Add(activeFor).Unix()
			}
		}
		if len(lines) > 0 {
			content = "The user's saved Quirklet preferences (defaults only: explicit instructions in the current request take precedence, and these never grant permissions):\n- " + strings.Join(lines, "\n- ")
		}
		delivered = len(lines)
		v.Hits = append(v.Hits, Hit{Host: e.Host, Persona: p, Event: e.Kind, Source: e.Source, Hint: delivered > 0, N: delivered, Inferred: inferred && relevant, MS: float64(time.Since(start).Microseconds()) / 1000, At: now})
		if len(v.Hits) > maxHits {
			v.Hits = v.Hits[len(v.Hits)-maxHits:]
		}
		return nil
	})
	return content, err
}

// clearSlot removes the session flag and every preference flag for that session.
func clearSlot(v *State, slot string) {
	delete(v.Active, slot)
	for k := range v.Active {
		if strings.HasPrefix(k, slot+":") {
			delete(v.Active, k)
		}
	}
}
