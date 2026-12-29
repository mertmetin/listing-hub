package homesearch

import (
	"context"
	"crypto/sha256"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Index holds the listings in memory. Ontario's active listings fit easily, and
// checking every vector is fast enough at that size, so there is no vector
// database to run. It refills from the hub's own tables at start-up.
type Index struct {
	mu      sync.RWMutex
	docs    map[string]*doc
	pending map[string]bool

	pendingPhotos map[string]bool
}

type doc struct {
	l      Listing
	hash   [32]byte
	chunks []chunk
	pics   [][]float32 // one per photo; nil if it couldn't be read
}

type chunk struct {
	text string
	toks map[string]int
	vec  []float32 // nil until the background job gets to it
}

func NewIndex() *Index {
	return &Index{docs: map[string]*doc{}, pending: map[string]bool{}, pendingPhotos: map[string]bool{}}
}

// Put adds or updates a listing. It can be found by filters and keywords at
// once; vectors follow. If only the price changed, the old vectors stay.
func (x *Index) Put(l Listing) {
	texts := l.Chunks()
	hash := sha256.Sum256([]byte(strings.Join(texts, "\n")))
	x.mu.Lock()
	defer x.mu.Unlock()
	old := x.docs[l.Key]
	d := &doc{l: l, hash: hash}
	x.docs[l.Key] = d
	if old != nil && same(old.l.photos(), l.photos()) {
		d.pics = old.pics
	} else if delete(x.pendingPhotos, l.Key); len(l.Photos) > 0 {
		x.pendingPhotos[l.Key] = true
	}
	if old != nil && old.hash == hash {
		d.chunks = old.chunks
		return
	}
	for _, t := range texts {
		d.chunks = append(d.chunks, chunk{text: t, toks: counts(tokens(t))})
	}
	delete(x.pending, l.Key)
	if len(d.chunks) > 0 {
		x.pending[l.Key] = true
	}
}

// Remove takes a listing out straight away (sold, leased, withdrawn).
func (x *Index) Remove(key string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.docs, key)
	delete(x.pending, key)
	delete(x.pendingPhotos, key)
}

func (x *Index) Len() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return len(x.docs)
}

// EmbedSome gives vectors to up to n waiting listings and says how many are
// left. Call it from a background loop, never from the alert path.
func (x *Index) EmbedSome(ctx context.Context, e Embedder, n int) (left int, err error) {
	x.mu.RLock()
	var todo []*doc
	for key := range x.pending {
		if len(todo) == n {
			break
		}
		todo = append(todo, x.docs[key])
	}
	x.mu.RUnlock()

	var texts []string
	for _, d := range todo {
		for _, c := range d.chunks {
			texts = append(texts, c.text)
		}
	}
	var vecs [][]float32
	if len(texts) > 0 {
		if vecs, err = e.Embed(ctx, texts); err != nil {
			return x.waiting(), err
		}
	}

	x.mu.Lock()
	defer x.mu.Unlock()
	for _, d := range todo {
		mine := vecs[:len(d.chunks)]
		vecs = vecs[len(d.chunks):]
		now := x.docs[d.l.Key]
		if now == nil || now.hash != d.hash {
			continue // removed or rewritten while we waited; it is still pending if it exists
		}
		// A new slice: searches may be reading the old one.
		chunks := make([]chunk, len(d.chunks))
		for i, c := range d.chunks {
			chunks[i] = chunk{text: c.text, toks: c.toks, vec: mine[i]}
		}
		next := *now
		next.chunks = chunks
		x.docs[d.l.Key] = &next
		delete(x.pending, d.l.Key)
	}
	return len(x.pending), nil
}

func (x *Index) waiting() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return len(x.pending)
}

// Places lists the cities and neighbourhoods this site has listings in.
func (x *Index) Places(site Site) []string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	seen := map[string]bool{}
	for _, d := range x.docs {
		if site.Allows(&d.l) {
			for _, p := range []string{d.l.City, d.l.Region} {
				if len(p) > 2 {
					seen[p] = true
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// pick returns the listings a site may show that pass the filters.
func (x *Index) pick(site Site, f *Filters) []*doc {
	x.mu.RLock()
	defer x.mu.RUnlock()
	var out []*doc
	for _, d := range x.docs {
		if site.Allows(&d.l) && (f == nil || f.Match(&d.l)) {
			out = append(out, d)
		}
	}
	return out
}

var wordRe = regexp.MustCompile(`[a-z0-9]+`)

var stop = map[string]bool{"the": true, "and": true, "for": true, "with": true, "to": true, "of": true,
	"in": true, "on": true, "a": true, "an": true, "is": true, "from": true, "at": true, "this": true, "or": true}

func tokens(s string) []string {
	var out []string
	for _, w := range wordRe.FindAllString(strings.ToLower(s), -1) {
		if len(w) < 2 || stop[w] {
			continue
		}
		// Enough stemming for listings: windows = window, renovated = renovate.
		switch {
		case len(w) > 5 && strings.HasSuffix(w, "ing"):
			w = w[:len(w)-3]
		case len(w) > 4 && strings.HasSuffix(w, "ed"):
			w = w[:len(w)-2]
		case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
			w = w[:len(w)-1]
		}
		out = append(out, strings.TrimSuffix(w, "e"))
	}
	return out
}

func counts(toks []string) map[string]int {
	m := map[string]int{}
	for _, t := range toks {
		m[t]++
	}
	return m
}
