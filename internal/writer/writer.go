// Package writer runs the v617 monotonic feedback writer: a small frozen
// recurrent network that turns preference feedback about one of four options
// into a personal memory matrix. Inference only; no training happens here.
//
// Memory has one 16-value persistent row per option (the personal matrix) and
// one 8-value temporary working row per option, cleared at task boundaries.
// Scores are a frozen linear readout of the persistent rows.
package writer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

const (
	Options  = 4
	Width    = 16 // persistent values per option
	Work     = 8  // temporary values per option
	fastW    = 8
	slowW    = 8
	slowRate = 0.1 // DualCell slow_step of the v618 anchor; not stored in the export
	hiddenW  = 49
	maxScale = 30
	Arch     = "v617-monotonic-writer"
	Format   = "quirklet-tensor-json-v1"
)

// Memory is one person's state for one four-option decision family.
type Memory struct {
	M [Options][Width]float64 `json:"m"`
	W [Options][Work]float64  `json:"w"`
}

type gru struct {
	wih, whh   []float64
	bih, bhh   []float64
	in, hidden int
}

type linear struct {
	w, b    []float64 // b may be nil
	in, out int
}

// Model holds the frozen weights of one exported checkpoint.
type Model struct {
	Name   string
	SHA256 string
	fast   gru
	slow   gru
	cell   gru
	read   []float64
	scale  float64
	hidden linear
	delta  linear
	scalar linear
}

type tensor struct {
	Shape  []int     `json:"shape"`
	Values []float64 `json:"values"`
}

type export struct {
	Format       string            `json:"format"`
	Architecture string            `json:"architecture"`
	Tensors      map[string]tensor `json:"tensors"`
}

type manifest struct {
	Files []struct {
		File   string `json:"file"`
		SHA256 string `json:"sha256"`
	} `json:"files"`
}

// LoadDir loads name (e.g. "writer-primary") from dir, verifying its SHA-256
// against dir/manifest.json before parsing.
func LoadDir(dir, name string) (*Model, error) {
	mb, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var man manifest
	if err = json.Unmarshal(mb, &man); err != nil {
		return nil, errors.New("invalid model manifest")
	}
	want := ""
	for _, f := range man.Files {
		if f.File == name+".json" {
			want = f.SHA256
		}
	}
	if want == "" {
		return nil, fmt.Errorf("model %s not in manifest", name)
	}
	b, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != want {
		return nil, fmt.Errorf("model %s checksum mismatch", name)
	}
	m, err := Parse(b)
	if err != nil {
		return nil, err
	}
	m.Name, m.SHA256 = name, want
	return m, nil
}

// Parse decodes an exported checkpoint and validates every tensor shape.
func Parse(b []byte) (*Model, error) {
	var e export
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, errors.New("invalid model JSON")
	}
	if e.Format != Format || e.Architecture != Arch {
		return nil, errors.New("unsupported model format or architecture")
	}
	var bad error
	get := func(name string, shape ...int) []float64 {
		t, ok := e.Tensors[name]
		n := 1
		for _, d := range shape {
			n *= d
		}
		if !ok || len(t.Shape) != len(shape) || len(t.Values) != n {
			bad = fmt.Errorf("tensor %s missing or misshapen", name)
			return make([]float64, n)
		}
		for i, d := range shape {
			if t.Shape[i] != d {
				bad = fmt.Errorf("tensor %s misshapen", name)
			}
		}
		for _, v := range t.Values {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				bad = fmt.Errorf("tensor %s not finite", name)
			}
		}
		return t.Values
	}
	cell := func(prefix string, in, h int) gru {
		return gru{get(prefix+".weight_ih", 3*h, in), get(prefix+".weight_hh", 3*h, h), get(prefix+".bias_ih", 3*h), get(prefix+".bias_hh", 3*h), in, h}
	}
	m := &Model{
		fast:   cell("anchor.gru.fast", 1, fastW),
		slow:   cell("anchor.gru.slow", 1+fastW, slowW),
		cell:   cell("cell", Width+3, Work),
		read:   get("anchor.read.weight", 1, Width),
		hidden: linear{get("hidden.weight", hiddenW, Width+3+Work), get("hidden.bias", hiddenW), Width + 3 + Work, hiddenW},
		delta:  linear{get("delta.weight", Width, hiddenW), nil, hiddenW, Width},
		scalar: linear{get("scalar.weight", 3, hiddenW), get("scalar.bias", 3), hiddenW, 3},
	}
	m.scale = math.Min(math.Exp(get("anchor.logscale")[0]), maxScale)
	if bad != nil {
		return nil, bad
	}
	if norm(m.read) == 0 {
		return nil, errors.New("degenerate readout")
	}
	return m, nil
}

func sigmoid(x float64) float64 { return 1 / (1 + math.Exp(-x)) }

// softplus matches torch.nn.functional.softplus (beta 1, threshold 20).
func softplus(x float64) float64 {
	if x > 20 {
		return x
	}
	return math.Log1p(math.Exp(x))
}

func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func norm(a []float64) float64 { return math.Sqrt(dot(a, a)) }

func (l linear) apply(x []float64) []float64 {
	y := make([]float64, l.out)
	for o := 0; o < l.out; o++ {
		y[o] = dot(l.w[o*l.in:(o+1)*l.in], x)
		if l.b != nil {
			y[o] += l.b[o]
		}
	}
	return y
}

// step matches torch.nn.GRUCell, gate order reset, update, new.
func (g gru) step(x, h []float64) []float64 {
	H := g.hidden
	gi := make([]float64, 3*H)
	gh := make([]float64, 3*H)
	for r := 0; r < 3*H; r++ {
		gi[r] = dot(g.wih[r*g.in:(r+1)*g.in], x) + g.bih[r]
		gh[r] = dot(g.whh[r*H:(r+1)*H], h) + g.bhh[r]
	}
	out := make([]float64, H)
	for i := 0; i < H; i++ {
		r := sigmoid(gi[i] + gh[i])
		z := sigmoid(gi[H+i] + gh[H+i])
		n := math.Tanh(gi[2*H+i] + r*gh[2*H+i])
		out[i] = (1-z)*n + z*h[i]
	}
	return out
}

func tanhAll(x []float64) []float64 {
	for i := range x {
		x[i] = math.Tanh(x[i])
	}
	return x
}

func cat(parts ...[]float64) []float64 {
	var out []float64
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// anchorGRU is the frozen dual-timescale proposal for one memory row.
func (m *Model) anchorGRU(event float64, row []float64) []float64 {
	f := m.fast.step([]float64{event}, row[:fastW])
	s := row[fastW:]
	p := m.slow.step(cat([]float64{event}, f), s)
	out := append([]float64{}, f...)
	for i := range s {
		out = append(out, s[i]+slowRate*(p[i]-s[i]))
	}
	return out
}

func (m *Model) value(row []float64) float64 { return m.scale * dot(m.read, row) }

func valid(option int) bool { return option >= 0 && option < Options }

// Observe applies an outcome for option with reward in [0, 1]
// (1 = the person was satisfied with it, 0 = strongly disappointed).
func (m *Model) Observe(mem *Memory, option int, reward float64) error {
	if !valid(option) || !(reward >= 0 && reward <= 1) {
		return errors.New("invalid observation")
	}
	old := append([]float64{}, mem.M[option][:]...)
	oldWork := append([]float64{}, mem.W[option][:]...)
	event := 2*reward - 1
	signal := []float64{event, 0, 0}
	proposal := m.anchorGRU(event, old)
	x := cat(old, signal)
	work := m.cell.step(x, oldWork)
	d := m.delta.apply(tanhAll(m.hidden.apply(cat(x, work))))
	corrected := make([]float64, Width)
	for i := range corrected {
		corrected[i] = proposal[i] + 0.5*math.Tanh(d[i])
	}
	// Desired score: the monotonic constraint. No current reward in the context.
	ctx := tanhAll(m.hidden.apply(cat(old, []float64{0, 0, 0}, oldWork)))
	s := m.scalar.apply(ctx)
	gain, offset, slope := sigmoid(s[0]), s[1], softplus(s[2])+0.05
	wanted := (1-gain)*m.value(old) + gain*6*math.Tanh(offset+slope*event)
	// Orthogonal projection onto the readout direction; nullspace preserved.
	vec := make([]float64, Width)
	for i := range vec {
		vec[i] = m.scale * m.read[i]
	}
	adj := (wanted - dot(corrected, vec)) / dot(vec, vec)
	for i := range corrected {
		mem.M[option][i] = corrected[i] + adj*vec[i]
	}
	copy(mem.W[option][:], work)
	return nil
}

// Declare applies an explicit statement in favour of option. scope is -1 for
// this task only, +1 for lasting, 0 when unknown.
func (m *Model) Declare(mem *Memory, option int, scope float64) error {
	if !valid(option) || (scope != -1 && scope != 0 && scope != 1) {
		return errors.New("invalid declaration")
	}
	old := mem.M[option][:]
	x := cat(old, []float64{0, 1, scope})
	work := m.cell.step(x, mem.W[option][:])
	d := m.delta.apply(tanhAll(m.hidden.apply(cat(x, work))))
	for i := 0; i < Width; i++ {
		mem.M[option][i] = old[i] + 0.5*math.Tanh(d[i])
	}
	copy(mem.W[option][:], work)
	return nil
}

// Reset ends a task: temporary working memory is cleared, the matrix is kept.
func (m *Model) Reset(mem *Memory) { mem.W = [Options][Work]float64{} }

// Scores returns the preference score of each option.
func (m *Model) Scores(mem *Memory) [Options]float64 {
	var s [Options]float64
	for o := range s {
		s[o] = m.value(mem.M[o][:])
	}
	return s
}

// Preferred returns the top option and its margin over the runner-up.
func (m *Model) Preferred(mem *Memory) (int, float64) {
	s := m.Scores(mem)
	best := 0
	for o := 1; o < Options; o++ {
		if s[o] > s[best] {
			best = o
		}
	}
	second := math.Inf(-1)
	for o := 0; o < Options; o++ {
		if o != best && s[o] > second {
			second = s[o]
		}
	}
	return best, s[best] - second
}
