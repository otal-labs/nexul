package redact

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	// window is how many bytes at each end of a learned value the scan hashes; shorter values are never learned.
	window = 8
	// maxLearned bounds a value's length: a longer secret is a key block or a blob, which a shape or nothing catches.
	maxLearned = 512
	// maxKnown bounds the set; past it the oldest value is forgotten so a newer one is learned.
	maxKnown = 20_000
	// maxBucket bounds the values sharing a head, which a scan confirms one by one wherever the head appears.
	maxBucket = 32
	// longValue is where a learned value stops needing a word of its own: no ordinary word is that long.
	longValue = 20
)

// learned is a value kept only as its length, 32 bits of a keyed hash of its last 8 bytes, and an HMAC of all of it.
type learned struct {
	n    int
	tail uint32
	sum  [sha256.Size]byte
}

type learnedRef struct {
	head uint32
	sum  [sha256.Size]byte
}

// knownSet finds learned values in a text without holding any of them: a rolling hash of every 8-byte window picks
// candidates by a 32-bit head, the tail's 32 bits drop most of them, and the HMAC of the whole value confirms one.
type knownSet struct {
	key       []byte
	base, pow uint64
	mu        sync.RWMutex
	filter    [1 << 16 / 64]uint64
	heads     map[uint32][]learned
	order     []learnedRef
	// probes and confirms count head lookups and HMACs, the two costs a scan must keep rare.
	probes, confirms atomic.Int64
	// grown counts the values learned, so a caller that keeps masked text knows when to mask it again.
	grown atomic.Uint64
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

// Learn makes every later Secrets call mask each value; the moment the server opens, resolves or mints a secret is
// when it calls this, so nothing is stored for matching beyond what memory already held.
func Learn(values ...string) {
	for _, v := range values {
		known.learn(v)
	}
}

// Generation moves whenever a value is learned: text masked under an older one may hold a secret known only since. Read it
// before masking, so a value learned meanwhile counts as newer.
func Generation() uint64 { return known.grown.Load() }

// Forget drops values that are secret no more, such as a token its successor replaced, so a value learned often does not
// push the others out of the set.
func Forget(values ...string) {
	for _, v := range values {
		if len(v) >= window {
			known.drop(learnedRef{uint32(known.hash(v) >> 32), known.mac(v)})
		}
	}
}

func (k *knownSet) drop(r learnedRef) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if i := slices.Index(k.order, r); i >= 0 {
		k.forget(r)
		k.order = slices.Delete(k.order, i, i+1)
	}
}

// LearnEnv learns the values a stack's environment marks secret by name; a secret reference names a value, never holds one.
func LearnEnv(env map[string]string) {
	for name, v := range env {
		if secretName(name) && !strings.Contains(v, "://") {
			known.learn(v)
		}
	}
}

func (k *knownSet) learn(v string) {
	// A URL's scheme and host are public and shared by many; the secret is what follows the host.
	if u, err := url.Parse(v); err == nil && u.Scheme != "" && u.Host != "" {
		v = v[strings.Index(v, u.Host)+len(u.Host):]
	}
	// A token a shape already hides whole needs no entry, so a session per sign-in never fills the set.
	if !learnable(v) || k.plainWhole(v) {
		return
	}
	k.add(v)
}

func (k *knownSet) plainWhole(v string) bool {
	out, n := k.plain(v)
	return n == 1 && (out == Placeholder || out == Masked)
}

// learnable keeps plain words out: an ordinary word learned as a secret would vanish from every trail and log line.
func learnable(v string) bool {
	if len(v) < window || len(v) > maxLearned || v[0] == '{' || v[0] == '[' || strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return false
	}
	if len(v) >= 16 {
		return true
	}
	var lower, upper, digit, symbol int
	for i := range len(v) {
		switch c := v[i]; {
		case 'a' <= c && c <= 'z':
			lower = 1
		case 'A' <= c && c <= 'Z':
			upper = 1
		case '0' <= c && c <= '9':
			digit = 1
		default:
			symbol = 1
		}
	}
	return lower+upper+digit+symbol >= 3
}

func (k *knownSet) add(v string) {
	sum, head := k.mac(v), uint32(k.hash(v)>>32)
	l := learned{len(v), uint32(k.hash(v[len(v)-window:]) >> 32), sum}
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, x := range k.heads[head] {
		if x.sum == sum {
			return
		}
	}
	if len(k.order) >= maxKnown {
		k.forget(k.order[0])
		k.order = k.order[1:]
	}
	if bucket := k.heads[head]; len(bucket) >= maxBucket {
		k.heads[head] = bucket[1:]
	}
	k.heads[head] = append(k.heads[head], l)
	k.order = append(k.order, learnedRef{head, sum})
	k.filter[(head&0xffff)>>6] |= 1 << (head & 63)
	k.grown.Add(1)
}

// forget drops one value; its filter bit stays, which costs a lookup now and then and never a wrong mask.
func (k *knownSet) forget(r learnedRef) {
	kept := k.heads[r.head][:0]
	for _, x := range k.heads[r.head] {
		if x.sum != r.sum {
			kept = append(kept, x)
		}
	}
	if len(kept) == 0 {
		delete(k.heads, r.head)
		return
	}
	k.heads[r.head] = kept
}

// find appends a span for every learned value in s that stands as its own word: one multiply per byte, a map read
// only where the filter says maybe, and an HMAC only where the tail matches too.
func (k *knownSet) find(s string, spans []span) []span {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if len(k.order) == 0 || len(s) < window {
		return spans
	}
	h := k.hash(s[:window])
	for i := 0; ; i++ {
		key := uint32(h >> 32)
		if k.filter[(key&0xffff)>>6]&(1<<(key&63)) != 0 {
			spans = k.match(s, i, key, spans)
		}
		if i+window >= len(s) {
			return spans
		}
		h = (h-uint64(s[i])*k.pow)*k.base + uint64(s[i+window])
	}
}

func (k *knownSet) match(s string, i int, key uint32, spans []span) []span {
	k.probes.Add(1)
	for _, l := range k.heads[key] {
		end := i + l.n
		if end > len(s) || l.n < longValue && !standsAlone(s, i, end) || uint32(k.hash(s[end-window:end])>>32) != l.tail {
			continue
		}
		k.confirms.Add(1)
		if sum := k.mac(s[i:end]); hmac.Equal(sum[:], l.sum[:]) {
			spans = append(spans, span{i, end, Masked, KindHeld})
		}
	}
	return spans
}

// standsAlone reports whether s[i:end] is not part of a longer word, so a learned value never cuts into one.
func standsAlone(s string, i, end int) bool {
	if i > 0 && isWordByte(s[i]) && isWordByte(s[i-1]) {
		return false
	}
	return end == len(s) || !isWordByte(s[end-1]) || !isWordByte(s[end])
}

func (k *knownSet) hash(s string) uint64 {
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
