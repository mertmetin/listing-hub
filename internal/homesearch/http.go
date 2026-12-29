package homesearch

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// API serves the two routes. Keys are the same "Bearer la_<site>_..." keys the
// hub already gives out; only their SHA-256 is kept here.
type API struct {
	Engine *Engine
	Keys   map[[32]byte]string // hash of key => site name
	PerMin int                 // searches per minute for each site; 0 means 300
	// OnSearch, if set, gets every search for the logs. The sentence itself can
	// hold personal details, so clean it before keeping it.
	OnSearch func(site string, a Answer, took time.Duration)

	mu     sync.Mutex
	minute time.Time
	used   map[string]int
}

func HashKey(key string) [32]byte { return sha256.Sum256([]byte(key)) }

func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/search", a.search)
	mux.HandleFunc("GET /v1/listings/{key}/similar", a.similar)
}

func (a *API) search(w http.ResponseWriter, r *http.Request) {
	site, ok := a.enter(w, r)
	if !ok {
		return
	}
	var in struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "send JSON like {\"query\": \"bright 2 bed under 2200\"}")
		return
	}
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" || len(in.Query) > 300 {
		fail(w, http.StatusBadRequest, "query must be 1 to 300 characters")
		return
	}
	start := time.Now()
	out := a.Engine.Search(r.Context(), site, in.Query, clamp(in.Limit))
	if a.OnSearch != nil {
		a.OnSearch(site.Name, out, time.Since(start))
	}
	reply(w, http.StatusOK, out)
}

func (a *API) similar(w http.ResponseWriter, r *http.Request) {
	site, ok := a.enter(w, r)
	if !ok {
		return
	}
	out, found := a.Engine.Similar(site, r.PathValue("key"), 6)
	if !found {
		// Same answer for "doesn't exist" and "not for this site".
		fail(w, http.StatusNotFound, "no such listing")
		return
	}
	reply(w, http.StatusOK, map[string]any{"results": out})
}

func (a *API) enter(w http.ResponseWriter, r *http.Request) (Site, bool) {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	site, known := Sites[a.Keys[HashKey(key)]]
	if !ok || !known {
		fail(w, http.StatusUnauthorized, "missing or unknown API key")
		return Site{}, false
	}
	limit := a.PerMin
	if limit == 0 {
		limit = 300
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if now := time.Now().Truncate(time.Minute); !now.Equal(a.minute) {
		a.minute, a.used = now, map[string]int{}
	}
	if a.used[site.Name]++; a.used[site.Name] > limit {
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, "too many searches, try again in a minute")
		return Site{}, false
	}
	return site, true
}

func clamp(n int) int {
	if n <= 0 {
		return 20
	}
	return min(n, 50)
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"error": msg})
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
