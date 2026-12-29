package homesearch

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sync"
	"time"
)

// Embedder turns texts into vectors. Swap the model by swapping this.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Prefixed adds the words some models want in front of a search or a document.
// Leaving them out makes those models look worse than they are.
type Prefixed struct {
	Embedder
	Prefix string
}

func (p Prefixed) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if p.Prefix == "" {
		return p.Embedder.Embed(ctx, texts)
	}
	in := make([]string, len(texts))
	for i, t := range texts {
		in[i] = p.Prefix + t
	}
	return p.Embedder.Embed(ctx, in)
}

// HTTPEmbedder talks to any service with an OpenAI-style /embeddings route:
// a hosted one, or a model on your own server, so listing text stays with you.
type HTTPEmbedder struct {
	URL, Model, Key string
	Client          *http.Client
}

func (h HTTPEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	body, _ := json.Marshal(map[string]any{"model": h.Model, "input": texts})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if h.Key != "" {
		req.Header.Set("Authorization", "Bearer "+h.Key)
	}
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedder: HTTP %d", res.StatusCode)
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&out); err != nil {
		return nil, err
	}
	vecs := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(vecs) || len(d.Embedding) == 0 {
			return nil, errors.New("embedder: unexpected answer")
		}
		vecs[d.Index] = unit(d.Embedding)
	}
	for _, v := range vecs {
		if v == nil {
			return nil, errors.New("embedder: a text is missing from the answer")
		}
	}
	return vecs, nil
}

func unit(v []float32) []float32 {
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	if n = math.Sqrt(n); n == 0 {
		return v
	}
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

func dot(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return float64(s)
}

// Saved remembers vectors, so a phrase is only ever embedded once. With a nil
// Next it answers from the file alone, which is how the tests run offline.
type Saved struct {
	Next Embedder
	Max  int // most entries to hold; 0 means no limit

	mu   sync.Mutex
	vecs map[string][]float32
}

func (s *Saved) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	var ask []string
	var at []int
	s.mu.Lock()
	for i, t := range texts {
		if v, ok := s.vecs[t]; ok {
			out[i] = v
		} else {
			ask, at = append(ask, t), append(at, i)
		}
	}
	s.mu.Unlock()
	if len(ask) == 0 {
		return out, nil
	}
	if s.Next == nil {
		return nil, fmt.Errorf("no saved vector for %q", ask[0])
	}
	got, err := s.Next.Embed(ctx, ask)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vecs == nil || (s.Max > 0 && len(s.vecs)+len(ask) > s.Max) {
		s.vecs = map[string][]float32{}
	}
	for i, v := range got {
		out[at[i]] = v
		s.vecs[ask[i]] = v
	}
	return out, nil
}

// Load and Save keep vectors as one byte per number: plenty for ranking.
func (s *Saved) Load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var raw map[string]string
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vecs = map[string][]float32{}
	for t, e := range raw {
		b, err := base64.StdEncoding.DecodeString(e)
		if err != nil {
			return err
		}
		v := make([]float32, len(b))
		for i, x := range b {
			v[i] = float32(int8(x))
		}
		s.vecs[t] = unit(v)
	}
	return nil
}

func (s *Saved) Save(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw := map[string]string{}
	for t, v := range s.vecs {
		var top float32
		for _, x := range v {
			top = max(top, float32(math.Abs(float64(x))))
		}
		b := make([]byte, len(v))
		for i, x := range v {
			b[i] = byte(int8(math.Round(float64(x / top * 127))))
		}
		raw[t] = base64.StdEncoding.EncodeToString(b)
	}
	b, err := json.MarshalIndent(raw, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
