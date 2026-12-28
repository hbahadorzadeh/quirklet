package local

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

const (
	digestChars = 12   // 48-bit truncated SHA-256; collisions only cause a spurious hint
	maxTerms    = 4096 // bounds the request body (about 64 KiB)
	maxDirs     = 64
)

// A style name in any common spelling: camelCase, camel case, snake-case,
// SCREAMING_SNAKE_CASE, PascalCase, kebab case ...
var explicitStyle = regexp.MustCompile(`(camel|pascal|snake|kebab)[\s_-]*case`)

// Words splits text into lowercase alphanumeric words. camelCase and
// PascalCase boundaries split, so cacheKey, cache_key and cache-key all become
// "cache key". A plural "s" is folded so "cache keys" also matches.
func Words(text string) []string {
	var words []string
	var b strings.Builder
	var prev rune
	flush := func() {
		if b.Len() > 0 {
			w := b.String()
			if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
				w = w[:len(w)-1]
			}
			words = append(words, w)
			b.Reset()
		}
	}
	for _, r := range text {
		switch {
		case unicode.IsUpper(r):
			if unicode.IsLower(prev) || unicode.IsDigit(prev) {
				flush()
			}
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			flush()
		}
		prev = r
	}
	flush()
	return words
}

// Phrase normalizes a trigger to the canonical form used for matching, or ""
// when it is not one or two words.
func Phrase(trigger string) string {
	w := Words(trigger)
	if len(w) == 0 || len(w) > 2 {
		return ""
	}
	return strings.Join(w, " ")
}

func digest(kind, value string) string {
	sum := sha256.Sum256([]byte("quirklet-" + kind + ":" + value))
	return hex.EncodeToString(sum[:])[:digestChars]
}

// TermDigest is the digest of a normalized one- or two-word phrase.
func TermDigest(phrase string) string { return digest("term", phrase) }

// DirDigest is the digest of a cleaned absolute directory.
func DirDigest(dir string) string { return digest("dir", filepath.Clean(dir)) }

// promptTerms returns digests of every unigram and bigram, deduplicated and
// capped. Raw words never leave the adapter.
func promptTerms(words []string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(p string) {
		d := TermDigest(p)
		if !seen[d] && len(out) < maxTerms {
			seen[d] = true
			out = append(out, d)
		}
	}
	for i, w := range words {
		add(w)
		if i+1 < len(words) {
			add(w + " " + words[i+1])
		}
	}
	return out
}

// dirTerms returns digests of cwd and each ancestor, so a preference saved for
// a project root applies in its subdirectories.
func dirTerms(cwd string) []string {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return nil
	}
	out := []string{}
	for d := filepath.Clean(cwd); len(out) < maxDirs; d = filepath.Dir(d) {
		out = append(out, DirDigest(d))
		if filepath.Dir(d) == d {
			break
		}
	}
	return out
}

// NormalizeHook is shared by the CLI and HTTP transports. Raw text and paths
// are never sent to the service or persisted; only digests and flags are.
func NormalizeHook(host, kind, source, session, prompt, cwd string) Event {
	ev := Event{Host: host, Kind: kind, Source: source}
	switch ev.Source {
	case "startup", "compact", "resume", "clear", "fork":
	default:
		ev.Source = ""
	}
	if session != "" {
		sum := sha256.Sum256([]byte(session))
		ev.Slot = hex.EncodeToString(sum[:])
	}
	words := Words(prompt)
	for i := 0; i+1 < len(words); i++ {
		if words[i] == "cache" && words[i+1] == "key" {
			ev.Relevant = true
			break
		}
	}
	// Explicit style requests override the hint; a single unambiguous style
	// is also passed on as feedback for the learned memory.
	styles := map[string]bool{}
	for _, m := range explicitStyle.FindAllStringSubmatch(strings.ToLower(prompt), -1) {
		styles[map[string]string{"kebab": "kebab-case", "snake": "snake_case", "camel": "camelCase", "pascal": "PascalCase"}[m[1]]] = true
	}
	ev.Override = len(styles) > 0
	if len(styles) == 1 {
		for st := range styles {
			ev.Style = st
		}
	}
	if kind == "UserPromptSubmit" {
		ev.Terms = promptTerms(words)
	}
	ev.Dirs = dirTerms(cwd)
	return ev
}
