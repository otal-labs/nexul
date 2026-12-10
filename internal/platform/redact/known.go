package redact

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const (
	// window is how many leading bytes of a learned value the scan hashes at every position; shorter values are not learned.
	window = 8
	// shortcut: learning stops at maxKnown values until a restart, enough for every secret a single instance holds.
	maxKnown = 20_000
)

// secretEnv is a stack environment name that marks its value secret.
var secretEnv = regexp.MustCompile(`(?i)(?:` + strings.Join(secretWords, "|") + `)$`)

// learned is a value kept only as its length and an HMAC under a key that lives and dies with the process.
type learned struct {
	n   int
	sum [sha256.Size]byte
}

// knownSet finds learned values in a text without holding any of them: a rolling hash of every 8-byte window picks
// candidates by a 32-bit head, which says too little to rebuild a value, and the HMAC of the whole value confirms one.
type knownSet struct {
	key       []byte
	base, pow uint64
	mu        sync.RWMutex
	filter    [1 << 16 / 64]uint64
	heads     map[uint32][]learned
	size      int
}

var known = newKnownSet()

func newKnownSet() *knownSet {
	k := &knownSet{key: make([]byte, 32), heads: map[uint32][]learned{}}
	var b [8]byte
	_, _ = rand.Read(k.key)
	_, _ = rand.Read(b[:])
	k.base, k.pow = binary.LittleEndian.Uint64(b[:])|1, 1
	for range window - 1 {
		k.pow *= k.base
	}
	return k
}

// Learn makes every later Secrets call mask each value; the moment the server opens or resolves a secret is when it
// calls this, so nothing is stored for matching beyond what memory already held.
func Learn(values ...string) {
	for _, v := range values {
		known.learn(v)
	}
}

// LearnEnv learns the values a stack's environment marks secret by name; a secret reference names a value, never holds one.
func LearnEnv(env map[string]string) {
	for name, v := range env {
		if secretEnv.MatchString(name) && !strings.Contains(v, "://") {
			known.learn(v)
		}
	}
}

func (k *knownSet) learn(v string) {
	if len(v) < window || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }) {
		return
	}
	k.add(v)
	// JSON escapes < > and & as \u00XX, so the trail's saved form of such a value is its escaped spelling.
	if escaped, _ := json.Marshal(v); string(escaped[1:len(escaped)-1]) != v {
		k.add(string(escaped[1 : len(escaped)-1]))
	}
}

func (k *knownSet) add(v string) {
	sum, key := k.mac(v), uint32(k.head(v)>>32)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.size >= maxKnown || slices.ContainsFunc(k.heads[key], func(l learned) bool { return l.sum == sum }) {
		return
	}
	k.heads[key] = append(k.heads[key], learned{len(v), sum})
	k.filter[(key&0xffff)>>6] |= 1 << (key & 63)
	k.size++
}

// find appends a span for every learned value in s: one multiply per byte, a map read only where the filter says maybe.
func (k *knownSet) find(s string, spans []span) []span {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.size == 0 || len(s) < window {
		return spans
	}
	h := k.head(s)
	for i := 0; ; i++ {
		key := uint32(h >> 32)
		if k.filter[(key&0xffff)>>6]&(1<<(key&63)) != 0 {
			for _, l := range k.heads[key] {
				if i+l.n > len(s) {
					continue
				}
				if sum := k.mac(s[i : i+l.n]); hmac.Equal(sum[:], l.sum[:]) {
					spans = append(spans, span{i, i + l.n, Masked})
				}
			}
		}
		if i+window >= len(s) {
			return spans
		}
		h = (h-uint64(s[i])*k.pow)*k.base + uint64(s[i+window])
	}
}

func (k *knownSet) head(s string) uint64 {
	var h uint64
	for i := range window {
		h = h*k.base + uint64(s[i])
	}
	return h
}

func (k *knownSet) mac(s string) [sha256.Size]byte {
	m := hmac.New(sha256.New, k.key)
	m.Write([]byte(s))
	return [sha256.Size]byte(m.Sum(nil))
}
