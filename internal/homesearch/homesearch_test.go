package homesearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake gives a text a direction per topic, so tests don't need a model.
type fake struct {
	mu    sync.Mutex
	calls []string
	fail  bool
	slow  time.Duration
}

func (f *fake) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	select {
	case <-time.After(f.slow):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if f.fail {
		return nil, errors.New("down")
	}
	f.mu.Lock()
	f.calls = append(f.calls, texts...)
	f.mu.Unlock()
	var out [][]float32
	for _, t := range texts {
		v := []float32{0.1, 0.1, 0.1}
		for i, topic := range []string{"bright sunny window", "quiet cul-de-sac", "office desk"} {
			for _, w := range strings.Fields(topic) {
				if strings.Contains(strings.ToLower(t), w) {
					v[i] = 1
				}
			}
		}
		out = append(out, unit(v))
	}
	return out, nil
}

func rental(key, remarks string) Listing {
	return Listing{Key: key, Feed: "idx", Status: "Active", ForRent: true, Display: true, Price: 2000, Beds: 2, Baths: 1,
		Type: "condo", City: "Ottawa", Region: "Centretown", County: "Ottawa", Remarks: remarks}
}

func engine(t *testing.T, e Embedder, ls ...Listing) *Engine {
	t.Helper()
	x := NewIndex()
	for _, l := range ls {
		x.Put(l)
	}
	if e != nil {
		_, _ = x.EmbedSome(context.Background(), e, 1000)
	}
	return &Engine{Index: x, Embed: e, Patience: 50 * time.Millisecond, ReasonAt: 0.5}
}

func keys(rs []Result) string {
	var k []string
	for _, r := range rs {
		k = append(k, r.Key)
	}
	return strings.Join(k, " ")
}

func TestParse(t *testing.T) {
	places := []string{"Ottawa", "Kanata", "Kanata Lakes", "Orleans"}
	for _, c := range []struct {
		site, text string
		want       Filters
		wishes     string
	}{
		{"hotrentals", "bright 2 bed under 2200, good for working from home", Filters{Rent: true, MinBeds: 2, MaxPrice: 2200}, "bright|working from home"},
		{"hotrentals", "two bedroom condo in Kanata Lakes, max $2,400 a month", Filters{Rent: true, MinBeds: 2, MaxPrice: 2400, Types: []string{"condo"}, Place: "Kanata Lakes"}, ""},
		{"hotrentals", "between 1800 and 2200 with parking for my dog", Filters{Rent: true, MinPrice: 1800, MaxPrice: 2200, Parking: 1, Pets: true}, ""},
		{"hotrentals", "studio near ottawa under 1.5k", Filters{Rent: true, Studio: true, Place: "Ottawa", MaxPrice: 1500}, ""},
		{"mertmetin", "townhouse in Orleans under 700", Filters{MaxPrice: 700000, Types: []string{"townhouse"}, Place: "Orleans"}, ""},
		{"mertmetin", "3 bed 2 bath from 500 to 700k", Filters{MinBeds: 3, MinBaths: 2, MinPrice: 500000, MaxPrice: 700000}, ""},
		{"mertmetin", "at least 3 beds over $1.2m, in-law suite", Filters{MinBeds: 3, MinPrice: 1200000}, "in-law suite"},
		{"mertmetin", "2 bed for rent under 2200", Filters{Rent: true, MinBeds: 2, MaxPrice: 2200}, ""},
		{"mertmetin", "kitchen with an island, low condo fees", Filters{}, "kitchen with an island|low monthly fees"},
		{"hotrentals", "2 beds under 2 grand", Filters{Rent: true, MinBeds: 2, MaxPrice: 2000}, ""},
		{"homestock", "dont want to pay more than 550000", Filters{MaxPrice: 550000}, ""},
		{"homestock", "house for rent under 700", Filters{MaxPrice: 700000, Types: []string{"house"}}, ""},
	} {
		q := Parse(c.text, Sites[c.site], places)
		if !reflect.DeepEqual(q.Filters, c.want) {
			t.Errorf("%s: %q\n got %+v\nwant %+v", c.site, c.text, q.Filters, c.want)
		}
		if got := strings.Join(q.Wishes, "|"); got != c.wishes {
			t.Errorf("%q wishes: got %q want %q", c.text, got, c.wishes)
		}
	}
}

func TestSearchesAboutPeopleAreIgnored(t *testing.T) {
	for _, s := range []string{"2 bed no kids", "2 bed, turkish tenants only", "2 bed only females", "2 bed adults only"} {
		q := Parse(s, Sites["hotrentals"], nil)
		if len(q.Ignored) != 1 || len(q.Wishes) != 0 || len(q.Avoid) != 0 {
			t.Errorf("%q: %+v", s, q)
		}
	}
	if q := Parse("good for kids", Sites["hotrentals"], nil); len(q.Ignored) != 0 || len(q.Wishes) != 1 {
		t.Errorf("a home for kids is a fine thing to ask: %+v", q)
	}
}

// The rule that matters most: a site never gets a listing it may not show.
func TestSitesOnlySeeTheirOwn(t *testing.T) {
	ok := rental("ok", "Sunny")
	sale := ok
	sale.Key, sale.ForRent, sale.Price = "sale", false, 600000
	vow := ok
	vow.Key, vow.Feed = "vow", "vow"
	unknown := ok
	unknown.Key, unknown.Feed = "unknown", ""
	leased := ok
	leased.Key, leased.Status = "leased", "Closed"
	hidden := ok
	hidden.Key, hidden.Display = "hidden", false
	toronto := ok
	toronto.Key, toronto.City, toronto.County = "toronto", "Toronto", "Toronto"
	e := engine(t, &fake{}, ok, sale, vow, unknown, leased, hidden, toronto)

	for site, want := range map[string]string{"hotrentals": "ok toronto", "mertmetin": "sale", "homestock": "sale"} {
		for _, text := range []string{"home", "sunny"} {
			if got := keys(e.Search(context.Background(), Sites[site], text, 50).Results); got != want {
				t.Errorf("%s %q: got %q want %q", site, text, got, want)
			}
		}
	}
	// Asking nicely doesn't help.
	if got := keys(e.Search(context.Background(), Sites["hotrentals"], "homes for sale", 50).Results); got != "ok toronto" {
		t.Errorf("hotrentals got sale listings: %q", got)
	}
	if got := keys(e.Search(context.Background(), Sites["mertmetin"], "for rent", 50).Results); got != "ok" {
		t.Errorf("mertmetin rentals: %q", got)
	}
	for _, k := range []string{"sale", "vow", "leased", "hidden", "nope"} {
		if _, found := e.Similar(Sites["hotrentals"], k, 5); found {
			t.Errorf("similar gave away %q", k)
		}
	}
	if got, _ := e.Similar(Sites["hotrentals"], "ok", 5); len(got) != 0 {
		t.Errorf("similar: %v", got)
	}
}

func TestMeaningBeatsMissingWords(t *testing.T) {
	e := engine(t, &fake{}, rental("windows", "Huge windows all around. Coin laundry"), rental("dark", "Lower level. Coin laundry"))
	a := e.Search(context.Background(), Sites["hotrentals"], "sunny", 5)
	if a.Mode != Hybrid || a.Results[0].Key != "windows" || !reflect.DeepEqual(a.Results[0].Reasons, []string{"Huge windows all around"}) {
		t.Errorf("%+v", a)
	}
}

func TestSearchSurvivesTheEmbedder(t *testing.T) {
	for name, f := range map[string]*fake{"down": {fail: true}, "slow": {slow: time.Second}} {
		e := engine(t, &fake{}, rental("a", "Coin laundry"), rental("b", "Sunny balcony"))
		e.Embed = f
		a := e.Search(context.Background(), Sites["hotrentals"], "sunny", 5)
		if a.Mode != Keyword || keys(a.Results) != "b a" {
			t.Errorf("%s: %+v", name, a)
		}
	}
}

func TestEmbedsOnlyWhatChanged(t *testing.T) {
	f := &fake{}
	l := rental("a", "Sunny corner unit")
	e := engine(t, f, l)
	l.Price = 1900
	e.Index.Put(l)
	if left, _ := e.Index.EmbedSome(context.Background(), f, 10); left != 0 || len(f.calls) != 1 {
		t.Errorf("a price change embedded again: %v", f.calls)
	}
	l.Remarks = "Quiet corner unit"
	e.Index.Put(l)
	if _, _ = e.Index.EmbedSome(context.Background(), f, 10); len(f.calls) != 2 {
		t.Errorf("new text was not embedded: %v", f.calls)
	}
	e.Index.Remove("a")
	if a := e.Search(context.Background(), Sites["hotrentals"], "corner", 5); a.Total != 0 {
		t.Error("a removed listing was found")
	}
}

func TestAvoid(t *testing.T) {
	e := engine(t, nil, rental("carpet", "Sunny. New carpet"), rental("none", "Sunny. No carpet"))
	if a := e.Search(context.Background(), Sites["hotrentals"], "sunny, no carpet", 5); keys(a.Results) != "none carpet" {
		t.Errorf("%+v", a)
	}
}

func TestFromRecord(t *testing.T) {
	r := map[string]any{"ListingKey": "X1", "StandardStatus": "Active", "TransactionType": "For Lease", "ListPrice": 2100.0,
		"PropertySubType": "Condo Apartment", "PetsAllowed": []any{"No"}, "LaundryFeatures": []any{"In-Suite Laundry"}}
	l := FromRecord(r, "idx")
	if !l.ForRent || l.Price != 2100 || l.Type != "condo" || l.Pets != "no" || l.Display || len(l.Features) != 1 {
		t.Errorf("%+v", l)
	}
}

func TestAPI(t *testing.T) {
	api := &API{Engine: engine(t, &fake{}, rental("a", "Sunny")), PerMin: 6, Keys: map[[32]byte]string{HashKey("good"): "hotrentals", HashKey("odd"): "nosuchsite"}}
	mux := http.NewServeMux()
	api.Routes(mux)
	do := func(method, path, key, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range []struct {
		method, path, key, body string
		want                    int
	}{
		{"POST", "/v1/search", "", `{"query":"sunny"}`, 401},
		{"POST", "/v1/search", "bad", `{"query":"sunny"}`, 401},
		{"POST", "/v1/search", "odd", `{"query":"sunny"}`, 401},
		{"POST", "/v1/search", "good", `{"query":"sunny"}`, 200},
		{"POST", "/v1/search", "good", `{"query":""}`, 400},
		{"POST", "/v1/search", "good", `{"query":"` + strings.Repeat("a", 5000) + `"}`, 400},
		{"GET", "/v1/listings/a/similar", "good", "", 200},
		{"GET", "/v1/listings/zzz/similar", "good", "", 404},
		{"POST", "/v1/search", "good", `{"query":"sunny"}`, 200},
		{"POST", "/v1/search", "good", `{"query":"sunny"}`, 429},
	} {
		if got := do(c.method, c.path, c.key, c.body); got != c.want {
			t.Errorf("%s %s key=%q: got %d want %d", c.method, c.path, c.key, got, c.want)
		}
	}
}

func TestSearchWhileUpdating(t *testing.T) { // run with -race
	e := engine(t, &fake{}, rental("a", "Sunny"), rental("b", "Quiet"))
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			e.Index.Put(rental("c", strings.Repeat("Office desk. ", i+1)))
			_, _ = e.Index.EmbedSome(context.Background(), &fake{}, 5)
			e.Search(context.Background(), Sites["hotrentals"], "sunny office", 5)
			e.Index.Remove("c")
		})
	}
	wg.Wait()
}

// About the size of all of Ontario: 60,000 listings, 8 sentences, 384 numbers.
func BenchmarkSearch60k(b *testing.B) {
	x := NewIndex()
	for i := range 60000 {
		l := rental("k"+string(rune('0'+i%10))+time.Duration(i).String(), "")
		d := &doc{l: l}
		for range 8 {
			v := make([]float32, 384)
			v[i%384] = 1
			d.chunks = append(d.chunks, chunk{text: "x", toks: map[string]int{"sunny": 1}, vec: v})
		}
		x.docs[l.Key] = d
	}
	q := Query{Filters: Filters{Rent: true}, Wishes: []string{"sunny"}}
	v := make([]float32, 384)
	v[3] = 1
	e := &Engine{Index: x, Embed: constant(v)}
	for b.Loop() {
		e.Run(context.Background(), Sites["hotrentals"], q, 20, Hybrid)
	}
}

type constant []float32

func (c constant) Embed(_ context.Context, t []string) ([][]float32, error) {
	out := make([][]float32, len(t))
	for i := range out {
		out[i] = c
	}
	return out, nil
}

// eyes sees what the photo's link says it shows.
type eyes struct{ fake }

func (e *eyes) Photos(ctx context.Context, urls []string) ([][]float32, error) {
	out, err := e.Embed(ctx, urls)
	for i, u := range urls {
		if strings.Contains(u, "broken") && err == nil {
			out[i] = nil
		}
	}
	return out, err
}

func (e *eyes) Words(ctx context.Context, w []string) ([][]float32, error) { return e.Embed(ctx, w) }

func TestPhotos(t *testing.T) {
	plain, shown := rental("plain", "Must be seen"), rental("shown", "Must be seen")
	plain.Photos = []string{"desk.jpg"}
	shown.Photos = []string{"broken.jpg", "desk.jpg", "sunny.jpg"}
	e := engine(t, &fake{}, plain, shown)
	look := &eyes{}
	e.Look, e.LookAt = look, 0.9
	if left, err := e.Index.EmbedPhotosSome(context.Background(), look, 10); left != 0 || err != nil {
		t.Fatal(left, err)
	}
	a := e.Search(context.Background(), Sites["hotrentals"], "sunny", 5)
	if !a.Looked || a.Results[0].Key != "shown" || len(a.Results[0].Photos) != 1 || a.Results[0].Photos[0].Photo != 3 || len(a.Results[1].Photos) != 0 {
		t.Errorf("%+v", a)
	}
	// Photos can't show an office job or a train.
	if a := e.Search(context.Background(), Sites["hotrentals"], "near the train", 5); a.Looked {
		t.Error("used photos for something they can't show")
	}
	// A price or text change keeps the photo vectors; new photos replace them.
	n := len(look.calls)
	shown.Price, shown.Remarks = 1900, "Now cheaper than ever"
	e.Index.Put(shown)
	_, _ = e.Index.EmbedSome(context.Background(), &fake{}, 10)
	if left, _ := e.Index.EmbedPhotosSome(context.Background(), look, 10); left != 0 || len(look.calls) != n {
		t.Error("photos embedded again")
	}
	if a := e.Search(context.Background(), Sites["hotrentals"], "sunny", 5); len(a.Results[0].Photos) != 1 {
		t.Errorf("lost the photo vectors: %+v", a)
	}
	shown.Photos = []string{"desk.jpg"}
	e.Index.Put(shown)
	if a := e.Search(context.Background(), Sites["hotrentals"], "sunny", 5); len(a.Results[0].Photos) != 0 {
		t.Error("old photos still count")
	}
	// The photo model being down only turns photos off.
	look.fail = true
	if a := e.Search(context.Background(), Sites["hotrentals"], "sunny", 5); a.Looked || a.Mode != Hybrid || len(a.Results) != 2 {
		t.Errorf("%+v", a)
	}
}

func TestVisible(t *testing.T) {
	for _, w := range []string{"bright", "kitchen with an island", "hardwood floors", "big closets"} {
		if !Visible(w) {
			t.Errorf("%q can be seen", w)
		}
	}
	for _, w := range []string{"near the train", "quiet street", "low condo fees", "working from home", "good schools"} {
		if Visible(w) {
			t.Errorf("%q can't be seen", w)
		}
	}
}

func haiku(t *testing.T, code int, stop, answer string, slow time.Duration) (*Haiku, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Api-Key") != "k" || r.Header.Get("Anthropic-Version") == "" {
			t.Error("missing headers")
		}
		var in struct {
			Model        string `json:"model"`
			OutputConfig struct {
				Format struct{ Type string }
			} `json:"output_config"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Model != haikuModel || in.OutputConfig.Format.Type != "json_schema" {
			t.Errorf("request: %+v", in)
		}
		time.Sleep(slow)
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"stop_reason": stop, "content": []any{map[string]string{"type": "text", "text": answer}}})
	}))
	t.Cleanup(srv.Close)
	return &Haiku{Key: "k", URL: srv.URL}, &calls
}

const goodAnswer = `{"listing":"sale","min_price":0,"max_price":2200,"min_beds":2,"min_baths":0,"parking":0,"studio":false,"pets":false,
"place":"centretown","types":[],"wishes":["Sunny","adults only"],"avoid":[],"ignored":[]}`

func TestHaikuReads(t *testing.T) {
	e := engine(t, &fake{}, rental("a", "Coin laundry"), rental("b", "Sunny balcony"))
	h, calls := haiku(t, 200, "end_turn", goodAnswer, 0)
	e.Reader = h
	for range 2 {
		a := e.Search(context.Background(), Sites["hotrentals"], "2 bedrooms, 2 grand and change, sunny", 5)
		// Haiku said "sale", but this site only has rentals. The place was matched to ours.
		want := Filters{Rent: true, MaxPrice: 2200, MinBeds: 2, Place: "Centretown"}
		if a.ReadBy != "haiku" || !reflect.DeepEqual(a.Filters, want) || !reflect.DeepEqual(a.Wishes, []string{"sunny"}) || len(a.Ignored) != 1 || keys(a.Results) != "b a" {
			t.Errorf("%+v", a)
		}
	}
	if *calls != 1 {
		t.Errorf("paid %d times for one search", *calls)
	}
}

func TestUnknownPlaceDoesNotEmptyThePage(t *testing.T) {
	e := engine(t, &fake{}, rental("a", "Sunny"))
	e.Reader, _ = haiku(t, 200, "end_turn", strings.Replace(goodAnswer, "centretown", "Atlantis", 1), 0)
	if a := e.Search(context.Background(), Sites["hotrentals"], "sunny in atlantis", 5); a.Total != 1 || a.Filters.Place != "" {
		t.Errorf("%+v", a)
	}
}

func TestRulesTakeOverFromHaiku(t *testing.T) {
	for name, c := range map[string]struct {
		code         int
		stop, answer string
		slow         time.Duration
	}{
		"down":        {500, "", "", 0},
		"slow":        {200, "end_turn", goodAnswer, 300 * time.Millisecond},
		"cut short":   {200, "max_tokens", goodAnswer, 0},
		"refused":     {200, "refusal", "", 0},
		"not json":    {200, "end_turn", "sure!", 0},
		"silly price": {200, "end_turn", strings.Replace(goodAnswer, `"min_price":0`, `"min_price":9000`, 1), 0},
		"odd type":    {200, "end_turn", strings.Replace(goodAnswer, `"types":[]`, `"types":["castle"]`, 1), 0},
	} {
		e := engine(t, &fake{}, rental("a", "Sunny"))
		e.ReadPatience = 100 * time.Millisecond
		e.Reader, _ = haiku(t, c.code, c.stop, c.answer, c.slow)
		if a := e.Search(context.Background(), Sites["hotrentals"], "sunny 1 bed", 5); a.ReadBy != "rules" || a.Total != 1 || a.Filters.MinBeds != 1 {
			t.Errorf("%s: %+v", name, a)
		}
	}
}
