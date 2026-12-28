package local

import (
	"errors"
	"time"

	"github.com/quirklet/quirklet/internal/writer"
)

// The cache-key naming family has exactly the writer's four options.
var NamingOptions = [writer.Options]string{"kebab-case", "snake_case", "camelCase", "PascalCase"}

const (
	maxWriterEvents = 1000
	// Training margin of the writer's hinge objective. With the shipped
	// checkpoints, about four consistent explicit choices cross it.
	confidentMargin = 0.4
	rewardChosen    = 0.9 // the user explicitly asked for this style
	rewardRejected  = 0.2 // the user overrode a style Quirklet had suggested
	WriterOn        = "on"
	WriterShadow    = "shadow" // learn, never deliver
	WriterOff       = "off"    // neither learn nor deliver
)

func namingOption(style string) int {
	for i, s := range NamingOptions {
		if s == style {
			return i
		}
	}
	return -1
}

// WriterEvent is one structured feedback event. It holds no prompt text: only
// the option index and the reward or declared scope.
type WriterEvent struct {
	Seq    int64     `json:"seq"`
	Kind   string    `json:"kind"` // observe, declare, reset
	Option int       `json:"option"`
	Reward float64   `json:"reward,omitempty"`
	Scope  float64   `json:"scope,omitempty"`
	At     time.Time `json:"at"`
}

// FamilyMemory is the personal memory matrix for one persona and decision
// family, derived from the retained event log by a specific model. The event
// log is the source of truth: a different model replays it from zero.
type FamilyMemory struct {
	Model     string        `json:"model,omitempty"`
	Memory    writer.Memory `json:"memory"`
	Events    []WriterEvent `json:"events"`
	Seq       int64         `json:"seq"`
	Truncated bool          `json:"truncated,omitempty"`
}

func (e WriterEvent) valid() bool {
	switch e.Kind {
	case "observe":
		return e.Option >= 0 && e.Option < writer.Options && e.Reward >= 0 && e.Reward <= 1
	case "declare":
		return e.Option >= 0 && e.Option < writer.Options && (e.Scope == -1 || e.Scope == 0 || e.Scope == 1)
	case "reset":
		return true
	}
	return false
}

func apply(m *writer.Model, mem *writer.Memory, e WriterEvent) error {
	switch e.Kind {
	case "observe":
		return m.Observe(mem, e.Option, e.Reward)
	case "declare":
		return m.Declare(mem, e.Option, e.Scope)
	case "reset":
		m.Reset(mem)
		return nil
	}
	return errors.New("invalid writer event")
}

// rebuild replays the whole retained log with model m.
func (f *FamilyMemory) rebuild(m *writer.Model) error {
	f.Memory = writer.Memory{}
	f.Model = ""
	if m == nil {
		return nil
	}
	for _, e := range f.Events {
		if err := apply(m, &f.Memory, e); err != nil {
			return err
		}
	}
	f.Model = m.SHA256
	return nil
}

// record appends an event and advances the matrix in commit order.
func (s *Store) record(v *State, persona string, e WriterEvent) error {
	if v.writerMode() == WriterOff || !e.valid() {
		return nil
	}
	if v.Writer == nil {
		v.Writer = map[string]*FamilyMemory{}
	}
	f := v.Writer[persona]
	if f == nil {
		f = &FamilyMemory{Events: []WriterEvent{}}
		v.Writer[persona] = f
	}
	if e.Kind == "reset" && (len(f.Events) == 0 || f.Events[len(f.Events)-1].Kind == "reset") {
		return nil // nothing temporary to clear
	}
	f.Seq++
	e.Seq, e.At = f.Seq, time.Now().UTC()
	f.Events = append(f.Events, e)
	if len(f.Events) > maxWriterEvents {
		f.Events = f.Events[len(f.Events)-maxWriterEvents:]
		f.Truncated = true
	}
	if s.model == nil {
		return nil
	}
	if f.Model != s.model.SHA256 {
		return f.rebuild(s.model)
	}
	return apply(s.model, &f.Memory, e)
}

func (v *State) writerMode() string {
	if v.WriterMode == "" {
		return WriterOn
	}
	return v.WriterMode
}

// SetModel attaches the frozen writer and rebuilds any matrix derived by a
// different model. A nil model disables learning delivery but keeps events.
func (s *Store) SetModel(m *writer.Model) error {
	s.mu.Lock()
	s.model = m
	s.mu.Unlock()
	return s.update(func(v *State) error {
		for _, f := range v.Writer {
			if m == nil || f.Model != m.SHA256 {
				if err := f.rebuild(m); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// inferredStyle returns the learned style when the matrix is confident.
func (s *Store) inferredStyle(v *State, persona string) string {
	f := v.Writer[persona]
	if s.model == nil || f == nil || f.Model != s.model.SHA256 || v.writerMode() != WriterOn {
		return ""
	}
	best, margin := s.model.Preferred(&f.Memory)
	if margin < confidentMargin {
		return ""
	}
	return NamingOptions[best]
}

// WriterStatus is a read-only summary for the CLI and dashboard.
type WriterStatus struct {
	Mode      string                  `json:"mode"`
	Model     string                  `json:"model,omitempty"`
	Persona   string                  `json:"persona"`
	Options   [writer.Options]string  `json:"options"`
	Scores    [writer.Options]float64 `json:"scores"`
	Preferred string                  `json:"preferred,omitempty"`
	Margin    float64                 `json:"margin"`
	Events    int                     `json:"events"`
	Explicit  string                  `json:"explicit"`
	Threshold float64                 `json:"threshold"`
}

func (s *Store) WriterStatus(persona string) (WriterStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := &s.s
	name, err := resolvePersona(v, persona)
	if err != nil {
		return WriterStatus{}, err
	}
	st := WriterStatus{Mode: v.writerMode(), Persona: name, Options: NamingOptions, Explicit: v.Styles[name], Threshold: confidentMargin}
	if s.model != nil {
		st.Model = s.model.Name
	}
	if f := v.Writer[name]; f != nil {
		st.Events = len(f.Events)
		if s.model != nil && f.Model == s.model.SHA256 {
			st.Scores = s.model.Scores(&f.Memory)
			best, margin := s.model.Preferred(&f.Memory)
			st.Margin = margin
			if margin > 0 {
				st.Preferred = NamingOptions[best]
			}
		}
	}
	return st, nil
}

func (s *Store) SetWriterMode(mode string) error {
	if mode != WriterOn && mode != WriterShadow && mode != WriterOff {
		return ErrInvalid
	}
	return s.update(func(v *State) error { v.WriterMode = mode; return nil })
}

// ResetWriter forgets the learned matrix and its events for persona.
func (s *Store) ResetWriter(persona string) error {
	return s.update(func(v *State) error {
		name, err := resolvePersona(v, persona)
		if err != nil {
			return err
		}
		delete(v.Writer, name)
		return nil
	})
}
