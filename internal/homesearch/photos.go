package homesearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// PhotoEmbedder puts photos and words in one space, so "kitchen with an
// island" can match a picture. Its vectors never mix with the text ones.
type PhotoEmbedder interface {
	// Photos returns one vector per URL, nil for a photo it couldn't read.
	Photos(ctx context.Context, urls []string) ([][]float32, error)
	Words(ctx context.Context, wishes []string) ([][]float32, error)
}

// MaxPhotos per listing: the first ones show the main rooms.
const MaxPhotos = 8

// PhotoMatch says which photo fits which wish. A site can show "see photo 3".
type PhotoMatch struct {
	Wish  string  `json:"wish"`
	Photo int     `json:"photo"` // 1 is the listing's first photo
	Score float64 `json:"score"`
}

// Things a photo can show. The model gives "low condo fees" as good a match as
// "fireplace", so its scores can't decide this; a word list has to.
var visible = regexp.MustCompile(`\b(?:bright|sunny|sunlit|sun[- ]filled|natural light|lots of light|airy|dark|windows?|skylights?|` +
	`modern|renovated|updated|upgraded|dated|vintage|character|kitchens?|islands?|cabinets?|cupboards?|counters?|quartz|granite|marble|stainless|backsplash|` +
	`bathrooms?|bathtub|tub|showers?|hardwood|wood floors?|tiles?|tiled|floors?|carpet|fireplaces?|high ceilings?|ceilings?|exposed brick|brick|beams?|open concept|` +
	`balcony|balconies|terrace|patio|deck|porch|veranda|yard|backyard|garden|fenced|pool|hot tub|driveway|garage|trees|closets?|walk-in|stairs|staircase|spacious|view|views)\b`)

// Visible says whether photos may be used for this wish.
func Visible(wish string) bool { return visible.MatchString(strings.ToLower(wish)) }

// EmbedPhotosSome is EmbedSome for photos. Run it in its own slower loop.
func (x *Index) EmbedPhotosSome(ctx context.Context, p PhotoEmbedder, n int) (left int, err error) {
	x.mu.RLock()
	type job struct {
		key  string
		urls []string
	}
	var todo []job
	var urls []string
	for key := range x.pendingPhotos {
		if len(todo) == n {
			break
		}
		j := job{key, x.docs[key].l.photos()}
		todo = append(todo, j)
		urls = append(urls, j.urls...)
	}
	left = len(x.pendingPhotos)
	x.mu.RUnlock()
	if len(todo) == 0 {
		return 0, nil
	}
	vecs, err := p.Photos(ctx, urls)
	if err != nil {
		return left, err
	}
	if len(vecs) != len(urls) {
		return left, errors.New("photo embedder: wrong number of vectors")
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, j := range todo {
		mine := vecs[:len(j.urls)]
		vecs = vecs[len(j.urls):]
		now := x.docs[j.key]
		if now == nil || !same(now.l.photos(), j.urls) {
			continue
		}
		next := *now
		next.pics = mine
		x.docs[j.key] = &next
		delete(x.pendingPhotos, j.key)
	}
	return len(x.pendingPhotos), nil
}

func (l Listing) photos() []string { return l.Photos[:min(len(l.Photos), MaxPhotos)] }

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// looks scores each listing by its best photo for each visible wish. Below the
// floor it's zero: the closest thing to a pool may be a fountain.
func looks(docs []*doc, words [][]float32, floor float64) []float64 {
	out := make([]float64, len(docs))
	for i, d := range docs {
		for _, w := range words {
			if s, at := bestPhoto(d, w); at >= 0 && s >= floor {
				out[i] += s / float64(len(words))
			}
		}
	}
	return out
}

func bestPhoto(d *doc, w []float32) (best float64, at int) {
	at = -1
	for i, v := range d.pics {
		if v == nil {
			continue
		}
		if s := dot(v, w); at < 0 || s > best {
			best, at = s, i
		}
	}
	return best, at
}

// HTTPPhotos talks to embedder/photos.py.
type HTTPPhotos struct {
	URL    string // like http://127.0.0.1:8091
	Client *http.Client
}

func (h HTTPPhotos) Photos(ctx context.Context, urls []string) ([][]float32, error) {
	return h.ask(ctx, "/photos", map[string]any{"urls": urls}, len(urls), true)
}

func (h HTTPPhotos) Words(ctx context.Context, wishes []string) ([][]float32, error) {
	return h.ask(ctx, "/words", map[string]any{"texts": wishes}, len(wishes), false)
}

func (h HTTPPhotos) ask(ctx context.Context, path string, in any, want int, gaps bool) ([][]float32, error) {
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("photo embedder: HTTP %d", res.StatusCode)
	}
	var out struct {
		Vectors [][]float32 `json:"vectors"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Vectors) != want {
		return nil, errors.New("photo embedder: wrong number of vectors")
	}
	for i, v := range out.Vectors {
		if len(v) > 0 {
			out.Vectors[i] = unit(v)
		} else if out.Vectors[i] = nil; !gaps {
			return nil, errors.New("photo embedder: a text is missing")
		}
	}
	return out.Vectors, nil
}
