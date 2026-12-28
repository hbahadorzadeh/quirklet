package local

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxPrefs       = 200
	maxPrefText    = 280
	maxTriggers    = 8
	maxProjectPath = 1024
)

// Preference is one owner-approved statement with its scope. A preference
// without triggers is general and delivered at session start; one with
// triggers is delivered only with prompts that mention one of them. Project
// limits it to a directory tree; Expires makes it a temporary exception.
// Agent-proposed preferences stay Pending until the owner approves them, so a
// prompt injection cannot silently persist instructions into later sessions.
type Preference struct {
	ID       string    `json:"id"`
	Text     string    `json:"text"`
	Triggers []string  `json:"triggers,omitempty"`
	Project  string    `json:"project,omitempty"`
	Expires  int64     `json:"expires,omitempty"`
	Source   string    `json:"source"`
	Pending  bool      `json:"pending,omitempty"`
	Created  time.Time `json:"created"`
}

// PreferenceInput is the untrusted request shape shared by HTTP, CLI and MCP.
type PreferenceInput struct {
	Text      string   `json:"text"`
	Triggers  []string `json:"triggers,omitempty"`
	Project   string   `json:"project,omitempty"`
	ExpiresIn int64    `json:"expires_in,omitempty"` // seconds from now; 0 = no expiry
}

var ErrNotFound = errors.New("preference not found")

func (p Preference) validate() error {
	if len(p.ID) != 8 {
		return ErrInvalid
	}
	if _, err := hex.DecodeString(p.ID); err != nil {
		return ErrInvalid
	}
	if p.Text == "" || utf8.RuneCountInString(p.Text) > maxPrefText || strings.IndexFunc(p.Text, unicode.IsControl) >= 0 {
		return ErrInvalid
	}
	if len(p.Triggers) > maxTriggers {
		return ErrInvalid
	}
	for _, t := range p.Triggers {
		if t == "" || Phrase(t) != t {
			return ErrInvalid
		}
	}
	if p.Project != "" && (!filepath.IsAbs(p.Project) || filepath.Clean(p.Project) != p.Project || len(p.Project) > maxProjectPath) {
		return ErrInvalid
	}
	if p.Source != "cli" && p.Source != "dashboard" && p.Source != "agent" {
		return ErrInvalid
	}
	return nil
}

// NewPreference validates and normalizes untrusted input.
func NewPreference(in PreferenceInput, source string, now time.Time) (Preference, error) {
	text := strings.Join(strings.Fields(in.Text), " ") // collapse newlines and tabs
	p := Preference{Text: text, Source: source, Pending: source == "agent", Created: now.UTC()}
	var id [4]byte
	if _, err := rand.Read(id[:]); err != nil {
		return p, err
	}
	p.ID = hex.EncodeToString(id[:])
	seen := map[string]bool{}
	for _, t := range in.Triggers {
		phrase := Phrase(t)
		if phrase == "" {
			return p, ErrInvalid
		}
		if !seen[phrase] {
			seen[phrase] = true
			p.Triggers = append(p.Triggers, phrase)
		}
	}
	if in.Project != "" {
		if !filepath.IsAbs(in.Project) {
			return p, ErrInvalid
		}
		p.Project = filepath.Clean(in.Project)
	}
	if in.ExpiresIn < 0 || in.ExpiresIn > 366*24*3600 {
		return p, ErrInvalid
	}
	if in.ExpiresIn > 0 {
		p.Expires = now.Add(time.Duration(in.ExpiresIn) * time.Second).Unix()
	}
	return p, p.validate()
}

func pruneExpired(v *State, now time.Time) {
	for name, list := range v.Prefs {
		kept := list[:0:0]
		for _, p := range list {
			if p.Expires == 0 || p.Expires > now.Unix() {
				kept = append(kept, p)
			}
		}
		if len(kept) == 0 {
			delete(v.Prefs, name)
		} else {
			v.Prefs[name] = kept
		}
	}
}

func resolvePersona(v *State, persona string) (string, error) {
	if persona == "" {
		persona = v.Persona
	}
	if _, ok := v.Styles[persona]; !ok {
		return "", ErrInvalid
	}
	return persona, nil
}

// AddPreference stores a preference for persona ("" = active persona).
func (s *Store) AddPreference(persona string, in PreferenceInput, source string) (Preference, error) {
	p, err := NewPreference(in, source, time.Now())
	if err != nil {
		return p, err
	}
	err = s.update(func(v *State) error {
		name, err := resolvePersona(v, persona)
		if err != nil {
			return err
		}
		pruneExpired(v, time.Now())
		if len(v.Prefs[name]) >= maxPrefs {
			return ErrConflict
		}
		v.Prefs[name] = append(v.Prefs[name], p)
		return nil
	})
	return p, err
}

// Preferences lists unexpired preferences for persona ("" = active persona).
func (s *Store) Preferences(persona string) (string, []Preference, error) {
	v := s.View()
	name, err := resolvePersona(&v, persona)
	if err != nil {
		return "", nil, err
	}
	now := time.Now().Unix()
	out := []Preference{}
	for _, p := range v.Prefs[name] {
		if p.Expires == 0 || p.Expires > now {
			out = append(out, p)
		}
	}
	return name, out, nil
}

func (s *Store) changePreference(persona, id string, fn func(list []Preference, i int) []Preference) error {
	return s.update(func(v *State) error {
		name, err := resolvePersona(v, persona)
		if err != nil {
			return err
		}
		for i, p := range v.Prefs[name] {
			if p.ID == id {
				list := fn(v.Prefs[name], i)
				if len(list) == 0 {
					delete(v.Prefs, name)
				} else {
					v.Prefs[name] = list
				}
				// Forget restoration flags for this preference in every session.
				for k := range v.Active {
					if strings.HasSuffix(k, ":"+id) {
						delete(v.Active, k)
					}
				}
				return nil
			}
		}
		return ErrNotFound
	})
}

// DeletePreference removes a preference by ID.
func (s *Store) DeletePreference(persona, id string) error {
	return s.changePreference(persona, id, func(list []Preference, i int) []Preference {
		return append(list[:i], list[i+1:]...)
	})
}

// ApprovePreference activates a pending (agent-proposed) preference.
func (s *Store) ApprovePreference(persona, id string) error {
	return s.changePreference(persona, id, func(list []Preference, i int) []Preference {
		list[i].Pending = false
		return list
	})
}
