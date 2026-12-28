package writer

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

const models = "../../release/models"

type golden struct {
	Models map[string][]struct {
		Ops []struct {
			Op     string  `json:"op"`
			Option int     `json:"option"`
			Reward float64 `json:"reward"`
			Scope  float64 `json:"scope"`
		} `json:"ops"`
		Scores [][]float64 `json:"scores"`
		Memory [][]float64 `json:"memory"`
		Work   [][]float64 `json:"work"`
	} `json:"models"`
}

// Golden vectors come from the PyTorch checkpoints (research repo,
// scripts/writer-golden.py). Go computes in float64, PyTorch in float32.
func TestParityWithPyTorch(t *testing.T) {
	b, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err = json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	const tol = 2e-4
	worst := 0.0
	check := func(what string, got, want float64) {
		t.Helper()
		d := math.Abs(got - want)
		if d > worst {
			worst = d
		}
		if d > tol*math.Max(1, math.Abs(want)) {
			t.Fatalf("%s: got %.7f want %.7f", what, got, want)
		}
	}
	for name, cases := range g.Models {
		m, err := LoadDir(models, name)
		if err != nil {
			t.Fatal(err)
		}
		steps := 0
		for ci, c := range cases {
			var mem Memory
			for i, op := range c.Ops {
				switch op.Op {
				case "observe":
					err = m.Observe(&mem, op.Option, op.Reward)
				case "declare":
					err = m.Declare(&mem, op.Option, op.Scope)
				case "reset":
					m.Reset(&mem)
				}
				if err != nil {
					t.Fatal(err)
				}
				s := m.Scores(&mem)
				for o := range s {
					check(name+" scores", s[o], c.Scores[i][o])
				}
				steps++
			}
			for o := 0; o < Options; o++ {
				for j := 0; j < Width; j++ {
					check(name+" memory", mem.M[o][j], c.Memory[o][j])
				}
				for j := 0; j < Work; j++ {
					check(name+" work", mem.W[o][j], c.Work[o][j])
				}
			}
			_ = ci
		}
		t.Logf("%s: %d cases, %d steps", name, len(cases), steps)
	}
	t.Logf("max abs deviation %.2e", worst)
}

func TestLoadRejectsTampering(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"manifest.json", "writer-primary.json"} {
		b, err := os.ReadFile(filepath.Join(models, f))
		if err != nil {
			t.Fatal(err)
		}
		if f != "manifest.json" {
			b[len(b)-3] ^= 1
		}
		_ = os.WriteFile(filepath.Join(dir, f), b, 0600)
	}
	if _, err := LoadDir(dir, "writer-primary"); err == nil {
		t.Fatal("tampered model accepted")
	}
	if _, err := LoadDir(dir, "writer-missing"); err == nil {
		t.Fatal("unknown model accepted")
	}
	if _, err := Parse([]byte(`{"format":"quirklet-tensor-json-v1","architecture":"v617-monotonic-writer","tensors":{}}`)); err == nil {
		t.Fatal("empty tensors accepted")
	}
}

func TestBehaviour(t *testing.T) {
	m, err := LoadDir(models, "writer-primary")
	if err != nil {
		t.Fatal(err)
	}
	var mem Memory
	if _, margin := m.Preferred(&mem); margin != 0 {
		t.Fatal("fresh memory has a preference")
	}
	// Repeated satisfaction with option 2 makes it preferred.
	for i := 0; i < 4; i++ {
		_ = m.Observe(&mem, 2, 0.9)
	}
	if best, margin := m.Preferred(&mem); best != 2 || margin <= 0 {
		t.Fatal(best, margin)
	}
	// Monotonic in reward: a better outcome never lowers the score.
	a, b := mem, mem
	_ = m.Observe(&a, 1, 0.3)
	_ = m.Observe(&b, 1, 0.31)
	if m.Scores(&b)[1] < m.Scores(&a)[1] {
		t.Fatal("reward ordering violated")
	}
	before := mem.M
	m.Reset(&mem)
	if mem.M != before || mem.W != ([Options][Work]float64{}) {
		t.Fatal("reset must only clear working memory")
	}
	if m.Observe(&mem, 4, 0.5) == nil || m.Observe(&mem, 0, 1.5) == nil || m.Declare(&mem, 0, 0.5) == nil {
		t.Fatal("invalid input accepted")
	}
}
