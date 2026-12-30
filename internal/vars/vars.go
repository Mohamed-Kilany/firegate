// Package vars handles variable scopes, placeholder resolution,
// generators, secret collection and masking.
package vars

import (
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var placeholderRe = regexp.MustCompile(`\{\{\s*((?:[^{}]|\{[^{}]*\})+?)\s*\}\}`)

// Scope is a chain of variable maps, highest precedence first.
const (
	PrioWorkspace = 10
	PrioEnv       = 20
	PrioSuite     = 30
	PrioScenario  = 40
	PrioExtracted = 50
	PrioCLI       = 60
)

type layer struct {
	prio int
	m    map[string]any
}

type Scope struct {
	mu        sync.Mutex
	layers    []layer // highest prio wins
	generated map[string]any
	rng       *rand.Rand
	seed      int64
	secrets   map[string]bool
	dotenv    map[string]string
}

func New(seed int64, dotenv map[string]string) *Scope {
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	return &Scope{
		generated: map[string]any{},
		rng:       rand.New(rand.NewSource(seed)),
		seed:      seed,
		secrets:   map[string]bool{},
		dotenv:    dotenv,
	}
}

func (s *Scope) Seed() int64 { return s.seed }

// Push adds a variable layer at the given priority.
func (s *Scope) Push(m map[string]any, prio int) {
	if m == nil {
		m = map[string]any{}
	}
	s.layers = append(s.layers, layer{prio: prio, m: m})
}

func (s *Scope) Set(name string, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.layers {
		if s.layers[i].prio == PrioExtracted {
			s.layers[i].m[name] = v
			return
		}
	}
	s.layers = append(s.layers, layer{prio: PrioExtracted, m: map[string]any{name: v}})
}

// Clone makes an independent scope sharing seed-derived generator state
// snapshot and secrets; used for parallel scenarios.
func (s *Scope) Clone() *Scope {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := New(s.seed+s.rng.Int63n(1_000_000), s.dotenv)
	for _, l := range s.layers {
		cp := make(map[string]any, len(l.m))
		for k, v := range l.m {
			cp[k] = v
		}
		c.layers = append(c.layers, layer{prio: l.prio, m: cp})
	}
	for k := range s.secrets {
		c.secrets[k] = true
	}
	return c
}

func (s *Scope) lookup(name string) (any, bool) {
	bestPrio := -1
	var best any
	found := false
	for _, l := range s.layers {
		if v, ok := l.m[name]; ok && l.prio >= bestPrio {
			best, bestPrio, found = v, l.prio, true
		}
	}
	return best, found
}

// Visible returns merged variables (highest priority wins), for UI/API.
func (s *Scope) Visible() map[string]any {
	out := map[string]any{}
	// lowest first so higher overwrites
	for prio := 0; prio <= 60; prio += 10 {
		for _, l := range s.layers {
			if l.prio == prio {
				for k, v := range l.m {
					out[k] = v
				}
			}
		}
	}
	return out
}

// ResolveString resolves placeholders. If the whole string is one
// placeholder, the typed value is returned.
func (s *Scope) ResolveString(str string) (any, error) {
	matches := placeholderRe.FindAllStringSubmatchIndex(str, -1)
	if len(matches) == 0 {
		return str, nil
	}
	if len(matches) == 1 && matches[0][0] == 0 && matches[0][1] == len(str) {
		name := strings.TrimSpace(str[matches[0][2]:matches[0][3]])
		return s.resolveOne(name)
	}
	var err error
	out := placeholderRe.ReplaceAllStringFunc(str, func(m string) string {
		sub := placeholderRe.FindStringSubmatch(m)
		v, e := s.resolveOne(strings.TrimSpace(sub[1]))
		if e != nil {
			err = e
			return m
		}
		return Stringify(v)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ResolveValue deep-resolves strings inside maps/slices.
func (s *Scope) ResolveValue(v any) (any, error) {
	switch t := v.(type) {
	case string:
		return s.ResolveString(t)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			rv, err := s.ResolveValue(x)
			if err != nil {
				return nil, err
			}
			out[k] = rv
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			rv, err := s.ResolveValue(x)
			if err != nil {
				return nil, err
			}
			out[i] = rv
		}
		return out, nil
	default:
		return v, nil
	}
}

func (s *Scope) resolveOne(name string) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.HasPrefix(name, "env.") {
		key := strings.TrimPrefix(name, "env.")
		val, ok := os.LookupEnv(key)
		if !ok {
			val, ok = s.dotenv[key]
		}
		if !ok {
			return nil, fmt.Errorf("environment variable %s is not set (referenced as {{env.%s}})", key, key)
		}
		if val != "" {
			s.secrets[val] = true
		}
		return val, nil
	}
	if v, ok := s.lookup(name); ok {
		// values may themselves contain placeholders
		if str, isStr := v.(string); isStr && strings.Contains(str, "{{") {
			// avoid recursion loops: resolve with lock released pattern via inner
			return s.resolveStringLocked(str, 0)
		}
		return v, nil
	}
	if isGenerator(name) {
		if v, ok := s.generated[name]; ok {
			return v, nil
		}
		v, err := s.generate(name)
		if err != nil {
			return nil, err
		}
		s.generated[name] = v
		return v, nil
	}
	return nil, fmt.Errorf("unknown variable {{%s}}", name)
}

func (s *Scope) resolveStringLocked(str string, depth int) (any, error) {
	if depth > 8 {
		return nil, fmt.Errorf("variable resolution loop at %q", str)
	}
	var err error
	out := placeholderRe.ReplaceAllStringFunc(str, func(m string) string {
		sub := placeholderRe.FindStringSubmatch(m)
		name := strings.TrimSpace(sub[1])
		if strings.HasPrefix(name, "env.") {
			key := strings.TrimPrefix(name, "env.")
			val, ok := os.LookupEnv(key)
			if !ok {
				val, ok = s.dotenv[key]
			}
			if !ok {
				err = fmt.Errorf("environment variable %s is not set", key)
				return m
			}
			if val != "" {
				s.secrets[val] = true
			}
			return val
		}
		if v, ok := s.lookup(name); ok {
			if inner, isStr := v.(string); isStr && strings.Contains(inner, "{{") {
				rv, e := s.resolveStringLocked(inner, depth+1)
				if e != nil {
					err = e
					return m
				}
				return Stringify(rv)
			}
			return Stringify(v)
		}
		if isGenerator(name) {
			if v, ok := s.generated[name]; ok {
				return Stringify(v)
			}
			v, e := s.generate(name)
			if e != nil {
				err = e
				return m
			}
			s.generated[name] = v
			return Stringify(v)
		}
		err = fmt.Errorf("unknown variable {{%s}}", name)
		return m
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func isGenerator(name string) bool {
	return strings.HasPrefix(name, "random.") || name == "now" ||
		strings.HasPrefix(name, "now+") || strings.HasPrefix(name, "now-") ||
		name == "timestamp" || name == "uuid"
}

var firstNames = []string{"Alice", "Bob", "Carol", "David", "Emma", "Frank", "Grace", "Hassan", "Ingrid", "Karim", "Layla", "Omar", "Nadia", "Peter", "Sara", "Tariq"}
var lastNames = []string{"Ahmed", "Brown", "Clark", "Davis", "Evans", "Farouk", "Garcia", "Haddad", "Ibrahim", "Jones", "Khan", "Lopez", "Mansour", "Nasser", "Osman", "Smith"}

func (s *Scope) generate(name string) (any, error) {
	switch {
	case name == "uuid" || name == "random.uuid":
		return s.uuid(), nil
	case name == "now":
		return time.Now().UTC().Format(time.RFC3339), nil
	case strings.HasPrefix(name, "now+") || strings.HasPrefix(name, "now-"):
		d, err := time.ParseDuration(name[3:])
		if err != nil {
			return nil, fmt.Errorf("bad duration in {{%s}}: %v", name, err)
		}
		return time.Now().UTC().Add(d).Format(time.RFC3339), nil
	case name == "timestamp":
		return time.Now().Unix(), nil
	case name == "random.name":
		return firstNames[s.rng.Intn(len(firstNames))] + " " + lastNames[s.rng.Intn(len(lastNames))], nil
	case name == "random.firstName":
		return firstNames[s.rng.Intn(len(firstNames))], nil
	case name == "random.lastName":
		return lastNames[s.rng.Intn(len(lastNames))], nil
	case name == "random.email":
		return fmt.Sprintf("user%d@example.com", s.rng.Intn(1_000_000)), nil
	case name == "random.int":
		return s.rng.Intn(1_000_000), nil
	case name == "random.string":
		return s.randString("abcdefghijklmnopqrstuvwxyz0123456789", 12), nil
	case strings.HasPrefix(name, "random.regex:"):
		return s.fromRegex(strings.TrimPrefix(name, "random.regex:"))
	case strings.HasPrefix(name, "random.int:"):
		parts := strings.Split(strings.TrimPrefix(name, "random.int:"), "-")
		if len(parts) != 2 {
			return nil, fmt.Errorf("random.int range must be min-max in {{%s}}", name)
		}
		lo, e1 := strconv.Atoi(parts[0])
		hi, e2 := strconv.Atoi(parts[1])
		if e1 != nil || e2 != nil || hi <= lo {
			return nil, fmt.Errorf("bad random.int range in {{%s}}", name)
		}
		return lo + s.rng.Intn(hi-lo), nil
	}
	return nil, fmt.Errorf("unknown generator {{%s}}", name)
}

func (s *Scope) uuid() string {
	b := make([]byte, 16)
	_, _ = s.rng.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (s *Scope) randString(alphabet string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[s.rng.Intn(len(alphabet))]
	}
	return string(b)
}

// fromRegex generates a string matching a small regex subset:
// character classes [a-z0-9], literals, {n} and {n,m} quantifiers, \d \w.
func (s *Scope) fromRegex(pattern string) (string, error) {
	var out strings.Builder
	i := 0
	for i < len(pattern) {
		var alphabet string
		var lit byte
		isLit := false
		switch {
		case pattern[i] == '[':
			end := strings.IndexByte(pattern[i:], ']')
			if end < 0 {
				return "", fmt.Errorf("unterminated character class in regex %q", pattern)
			}
			class := pattern[i+1 : i+end]
			alpha, err := expandClass(class)
			if err != nil {
				return "", err
			}
			alphabet = alpha
			i += end + 1
		case pattern[i] == '\\' && i+1 < len(pattern):
			switch pattern[i+1] {
			case 'd':
				alphabet = "0123456789"
			case 'w':
				alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"
			default:
				lit, isLit = pattern[i+1], true
			}
			i += 2
		case pattern[i] == '.':
			alphabet = "abcdefghijklmnopqrstuvwxyz"
			i++
		default:
			lit, isLit = pattern[i], true
			i++
		}
		count := 1
		if i < len(pattern) && pattern[i] == '{' {
			end := strings.IndexByte(pattern[i:], '}')
			if end < 0 {
				return "", fmt.Errorf("unterminated quantifier in regex %q", pattern)
			}
			spec := pattern[i+1 : i+end]
			if strings.Contains(spec, ",") {
				p := strings.SplitN(spec, ",", 2)
				lo, _ := strconv.Atoi(p[0])
				hi, _ := strconv.Atoi(p[1])
				if hi < lo {
					hi = lo
				}
				count = lo
				if hi > lo {
					count = lo + s.rng.Intn(hi-lo+1)
				}
			} else {
				n, err := strconv.Atoi(spec)
				if err != nil {
					return "", fmt.Errorf("bad quantifier {%s}", spec)
				}
				count = n
			}
			i += end + 1
		} else if i < len(pattern) && pattern[i] == '+' {
			count = 1 + s.rng.Intn(8)
			i++
		} else if i < len(pattern) && pattern[i] == '*' {
			count = s.rng.Intn(8)
			i++
		}
		for c := 0; c < count; c++ {
			if isLit {
				out.WriteByte(lit)
			} else {
				out.WriteByte(alphabet[s.rng.Intn(len(alphabet))])
			}
		}
	}
	return out.String(), nil
}

func expandClass(class string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(class); i++ {
		if i+2 < len(class) && class[i+1] == '-' {
			for c := class[i]; c <= class[i+2]; c++ {
				b.WriteByte(c)
			}
			i += 2
		} else {
			b.WriteByte(class[i])
		}
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("empty character class")
	}
	return b.String(), nil
}

// Mask replaces every collected secret value in text with ***.
func (s *Scope) Mask(text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for secret := range s.secrets {
		if len(secret) >= 3 {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	return text
}

// AddSecret registers a value to mask (e.g. extracted tokens).
func (s *Scope) AddSecret(v string) {
	if len(v) < 3 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets[v] = true
}

func Stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", t)
	}
}

// LoadDotEnv reads KEY=VALUE lines from a .env file if present.
func LoadDotEnv(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out
}
