package homesearch

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"
)

// Mode says how the results were ranked.
type Mode string

const (
	Newest  Mode = "newest"  // filters only, newest first
	Keyword Mode = "keyword" // words in common
	Meaning Mode = "meaning" // embeddings
	Hybrid  Mode = "hybrid"  // both
)

type Result struct {
	Key     string       `json:"key"`
	Score   float64      `json:"score"`
	Reasons []string     `json:"reasons,omitempty"` // sentences copied from the listing, never written by a model
	Photos  []PhotoMatch `json:"photos,omitempty"`
}

type Answer struct {
	Query
	ReadBy  string   `json:"read_by"` // "haiku" or "rules"
	Mode    Mode     `json:"mode"`
	Total   int      `json:"total"`
	Results []Result `json:"results"`
	// Photos were used in the ranking.
	Looked bool `json:"looked_at_photos"`
}

type Engine struct {
	Index *Index
	Embed Embedder
	// Reader understands the sentence; nil means the rules in Parse.
	Reader Reader
	// How long a search waits for Reader before the rules take over.
	ReadPatience time.Duration
	// How long a search waits for the embedder before going on without it.
	Patience time.Duration
	// A sentence is only shown as a reason above this similarity. It depends
	// on the model: set it from cmd/searcheval when the model changes.
	ReasonAt float64
	// Look adds photos to the ranking; nil leaves them out. LookAt is the score
	// a photo needs before it counts. It depends on the model too.
	Look   PhotoEmbedder
	LookAt float64
}

func (e *Engine) Search(ctx context.Context, site Site, text string, limit int) Answer {
	q, by := e.read(ctx, site, text)
	a := e.Run(ctx, site, q, limit, Hybrid)
	a.ReadBy = by
	return a
}

func (e *Engine) read(ctx context.Context, site Site, text string) (Query, string) {
	places := e.Index.Places(site)
	if e.Reader != nil {
		wait := e.ReadPatience
		if wait == 0 {
			wait = 2 * time.Second
		}
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		if q, err := e.Reader.Read(ctx, text, site); err == nil {
			// Only filter by a place that exists here. Otherwise rank by it, so a
			// typo or a missing neighbourhood doesn't empty the page.
			if want := q.Filters.Place; want != "" {
				q.Filters.Place = ""
				for _, p := range places {
					if strings.EqualFold(p, want) {
						q.Filters.Place = p
					}
				}
				if q.Filters.Place == "" {
					q.Wishes = append(append([]string{}, q.Wishes...), "in "+want)
				}
			}
			return q, "haiku"
		}
	}
	return Parse(text, site, places), "rules"
}

// Run ranks one parsed query. If the embedder is slow or down it falls back to
// keywords, so search never breaks because of the AI part.
func (e *Engine) Run(ctx context.Context, site Site, q Query, limit int, mode Mode) Answer {
	docs := e.Index.pick(site, &q.Filters)
	sort.Slice(docs, func(i, j int) bool { // newest first, then by key: always the same order
		if !docs[i].l.Listed.Equal(docs[j].l.Listed) {
			return docs[i].l.Listed.After(docs[j].l.Listed)
		}
		return docs[i].l.Key < docs[j].l.Key
	})
	if len(q.Wishes) == 0 {
		mode = Newest
	}

	var wishes [][]float32
	if mode == Hybrid || mode == Meaning {
		if e.Embed != nil {
			wait, cancel := context.WithTimeout(ctx, e.patience())
			wishes, _ = e.Embed.Embed(wait, q.Wishes)
			cancel()
		}
		if wishes == nil {
			mode = Keyword
		}
	}

	var seen []string // the wishes a photo can show
	var looked [][]float32
	if mode == Hybrid && e.Look != nil {
		for _, w := range q.Wishes {
			if Visible(w) {
				seen = append(seen, w)
			}
		}
		if len(seen) > 0 {
			wait, cancel := context.WithTimeout(ctx, e.patience())
			looked, _ = e.Look.Words(wait, seen)
			cancel()
		}
	}

	score := make([]float64, len(docs))
	var words, sense []float64
	if mode == Keyword || mode == Hybrid {
		words = bm25(docs, q.Wishes)
	}
	if mode == Meaning || mode == Hybrid {
		sense = closeness(docs, wishes)
	}
	switch mode {
	case Keyword:
		score = words
	case Meaning:
		score = sense
	case Hybrid:
		// Scores from the two lists don't compare, but positions do.
		addRanks(score, words, 0.35)
		addRanks(score, sense, 1)
		if looked != nil {
			addRanks(score, looks(docs, looked, e.LookAt), 1)
		}
	}
	for i, d := range docs {
		if mode != Newest && mentions(d, q.Avoid) {
			score[i] -= 1
		}
	}

	order := make([]int, len(docs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return score[order[a]] > score[order[b]] })

	out := Answer{Query: q, Mode: mode, Total: len(docs), Results: []Result{}, Looked: looked != nil}
	for _, i := range order[:min(limit, len(order))] {
		r := Result{Key: docs[i].l.Key, Score: math.Round(score[i]*1e4) / 1e4}
		if wishes != nil {
			r.Reasons = reasons(docs[i], wishes, e.ReasonAt)
		}
		for n, w := range looked {
			if s, at := bestPhoto(docs[i], w); at >= 0 && s >= e.LookAt {
				r.Photos = append(r.Photos, PhotoMatch{Wish: seen[n], Photo: at + 1, Score: math.Round(s*1e3) / 1e3})
			}
		}
		out.Results = append(out.Results, r)
	}
	return out
}

// Similar finds listings like this one: same rent or sale, near in price and
// size, then closest in description. ok is false if this site can't show it.
func (e *Engine) Similar(site Site, key string, limit int) (out []Result, ok bool) {
	var me *doc
	for _, d := range e.Index.pick(site, nil) {
		if d.l.Key == key {
			me = d
		}
	}
	if me == nil {
		return nil, false
	}
	f := Filters{Rent: me.l.ForRent, MinPrice: me.l.Price * 80 / 100, MaxPrice: me.l.Price * 120 / 100, MinBeds: max(0, me.l.Beds-1)}
	out = []Result{}
	for _, d := range e.Index.pick(site, &f) {
		if d == me || d.l.Key == key || d.l.Beds > me.l.Beds+1 || d.l.City != me.l.City {
			continue
		}
		// Each of my sentences finds its closest sentence over there.
		var sum float64
		n := 0
		for _, c := range me.chunks {
			if c.vec != nil {
				best, _ := nearest(d, c.vec)
				sum += best
				n++
			}
		}
		s := sum / float64(max(1, n))
		if d.l.Region == me.l.Region {
			s += 0.03
		}
		out = append(out, Result{Key: d.l.Key, Score: math.Round(s*1e4) / 1e4})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Key < out[j].Key
	})
	return out[:min(limit, len(out))], true
}

func (e *Engine) patience() time.Duration {
	if e.Patience > 0 {
		return e.Patience
	}
	return 800 * time.Millisecond
}

// closeness: each wish is matched to the listing's best sentence, then the
// wishes are averaged, so a home has to answer all of them to score well.
func closeness(docs []*doc, wishes [][]float32) []float64 {
	out := make([]float64, len(docs))
	for i, d := range docs {
		for _, w := range wishes {
			best, _ := nearest(d, w)
			out[i] += best / float64(len(wishes))
		}
	}
	return out
}

func nearest(d *doc, v []float32) (best float64, at int) {
	at = -1
	for i, c := range d.chunks {
		if c.vec == nil {
			continue
		}
		if s := dot(c.vec, v); at < 0 || s > best {
			best, at = s, i
		}
	}
	return best, at
}

func reasons(d *doc, wishes [][]float32, floor float64) []string {
	var out []string
	for _, w := range wishes {
		if s, at := nearest(d, w); at >= 0 && s >= floor {
			out = addAll(out, []string{d.chunks[at].text})
		}
	}
	return out
}

// bm25 is standard keyword ranking over the listings that passed the filters.
func bm25(docs []*doc, wishes []string) []float64 {
	want := map[string]bool{}
	for _, w := range wishes {
		for _, t := range tokens(w) {
			want[t] = true
		}
	}
	length := make([]float64, len(docs))
	tf := make([]map[string]int, len(docs))
	df := map[string]int{}
	var avg float64
	for i, d := range docs {
		tf[i] = map[string]int{}
		for _, c := range d.chunks {
			for t, n := range c.toks {
				length[i] += float64(n)
				if want[t] {
					tf[i][t] += n
				}
			}
		}
		for t := range tf[i] {
			df[t]++
		}
		avg += length[i] / float64(len(docs))
	}
	out := make([]float64, len(docs))
	for i := range docs {
		for t, n := range tf[i] {
			idf := math.Log(1 + (float64(len(docs)-df[t])+0.5)/(float64(df[t])+0.5))
			out[i] += idf * float64(n) * 2.2 / (float64(n) + 1.2*(0.25+0.75*length[i]/max(avg, 1)))
		}
	}
	return out
}

// addRanks is reciprocal rank fusion. A listing with a score of zero isn't in
// the list at all; equal scores share a position.
func addRanks(into, from []float64, weight float64) {
	order := make([]int, 0, len(from))
	for i, s := range from {
		if s > 0 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return from[order[a]] > from[order[b]] })
	place := 0
	for n, i := range order {
		if n == 0 || from[i] != from[order[n-1]] {
			place = n + 1
		}
		into[i] += weight * 60 / float64(60+place)
	}
}

// mentions: does the listing have something the person wants to avoid? "No
// carpet" and "carpet-free" in a listing don't count against it.
func mentions(d *doc, avoid []string) bool {
	for _, a := range avoid {
		t := tokens(a)
		if len(t) == 0 {
			continue
		}
		for _, c := range d.chunks {
			if c.toks[t[0]] > 0 && c.toks["no"] == 0 && c.toks["fre"] == 0 && c.toks["not"] == 0 {
				return true
			}
		}
	}
	return false
}
