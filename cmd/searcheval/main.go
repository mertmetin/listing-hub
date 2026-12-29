// searcheval scores the 50 test searches four ways, on made-up listings.
//
//	go run ./cmd/searcheval                       uses the saved vectors, no network
//	go run ./cmd/searcheval -embed URL -model M   tries another model
//	go run ./cmd/searcheval -embed URL -save      ... and saves its vectors
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"sort"
	"time"

	"github.com/mertmetin/listing-alerts/internal/homesearch"
)

func main() {
	url := flag.String("embed", "", "OpenAI-style embeddings URL")
	model := flag.String("model", "", "model name to send")
	save := flag.Bool("save", false, "save the vectors to internal/homesearch/testdata/vectors.json")
	qp := flag.String("query-prefix", "", "words the model wants before a search")
	dp := flag.String("doc-prefix", "", "words the model wants before a listing sentence")
	verbose := flag.Bool("v", false, "show every search")
	flag.Parse()

	saved := &homesearch.Saved{}
	if *url == "" {
		check(saved.Load("internal/homesearch/testdata/vectors.json"))
	} else {
		saved.Next = homesearch.HTTPEmbedder{URL: *url, Model: *model, Key: os.Getenv("EMBED_KEY")}
	}
	var records []map[string]any
	var searches []struct {
		Site, Query string
		Traits      []string
	}
	truth := map[string][]string{}
	read("internal/homesearch/testdata/listings.json", &records)
	read("internal/homesearch/testdata/searches.json", &searches)
	read("internal/homesearch/testdata/truth.json", &truth)

	x := homesearch.NewIndex()
	for _, r := range records {
		x.Put(homesearch.FromRecord(r, "idx"))
	}
	start := time.Now()
	for left := 1; left > 0; {
		var err error
		left, err = x.EmbedSome(context.Background(), homesearch.Prefixed{Embedder: saved, Prefix: *dp}, 100)
		check(err)
	}
	took := time.Since(start)
	e := &homesearch.Engine{Index: x, Embed: homesearch.Prefixed{Embedder: saved, Prefix: *qp}, Patience: 60e9}

	modes := []homesearch.Mode{homesearch.Newest, homesearch.Keyword, homesearch.Meaning, homesearch.Hybrid}
	each := map[homesearch.Mode][]float64{}
	ndcg, top5 := map[homesearch.Mode]float64{}, map[homesearch.Mode]float64{}
	for _, s := range searches {
		site := homesearch.Sites[s.Site]
		q := homesearch.Parse(s.Query, site, x.Places(site))
		line := ""
		for _, m := range modes {
			a := e.Run(context.Background(), site, q, 1000, m)
			if a.Mode != m {
				log.Fatalf("%q ran as %s, not %s", s.Query, a.Mode, m)
			}
			var gains []float64
			for _, r := range a.Results {
				gains = append(gains, share(truth[r.Key], s.Traits))
			}
			n, p := score(gains, 10), 0.0
			for _, g := range gains[:min(5, len(gains))] {
				if g == 1 {
					p += 1 / float64(min(5, len(gains)))
				}
			}
			each[m] = append(each[m], n)
			ndcg[m] += n / float64(len(searches))
			top5[m] += p / float64(len(searches))
			line += fmt.Sprintf(" %-7s %.2f", m, n)
		}
		if *verbose {
			fmt.Printf("%-52s%s  %+v %v\n", s.Query, line, q.Filters, q.Wishes)
		}
	}
	fmt.Printf("\n%-10s %10s %22s\n", "ranking", "nDCG@10", "top 5 that fit fully")
	for _, m := range modes {
		fmt.Printf("%-10s %10.3f %21.0f%%\n", m, ndcg[m], top5[m]*100)
	}
	for _, m := range modes[2:] {
		low, high := gain(each[m], each[homesearch.Keyword])
		fmt.Printf("%s minus keyword: %+.3f, 95%% range %+.3f to %+.3f\n", m, ndcg[m]-ndcg[homesearch.Keyword], low, high)
	}
	if *url != "" {
		fmt.Printf("embedding all listings took %s\n", took.Round(time.Millisecond))
	}
	if *save {
		check(saved.Save("internal/homesearch/testdata/vectors.json"))
	}
}

// gain resamples the searches 5,000 times, to show how much of a difference
// could be luck. If the range includes zero, don't claim a winner.
func gain(a, b []float64) (low, high float64) {
	r := rand.New(rand.NewPCG(1, 2))
	var ds []float64
	for range 5000 {
		d := 0.0
		for range a {
			i := r.IntN(len(a))
			d += (a[i] - b[i]) / float64(len(a))
		}
		ds = append(ds, d)
	}
	sort.Float64s(ds)
	return ds[125], ds[4874]
}

// share is how much of what was asked a listing has: 1 for all of it.
func share(has, want []string) float64 {
	n := 0.0
	for _, w := range want {
		for _, h := range has {
			if h == w {
				n++
			}
		}
	}
	return n / float64(len(want))
}

func score(gains []float64, k int) float64 {
	dcg := func(g []float64) (s float64) {
		for i := 0; i < min(k, len(g)); i++ {
			s += g[i] / math.Log2(float64(i+2))
		}
		return
	}
	best := append([]float64(nil), gains...)
	sort.Sort(sort.Reverse(sort.Float64Slice(best)))
	if len(best) == 0 || best[0] == 0 {
		return 0
	}
	return dcg(gains) / dcg(best)
}

func read(path string, into any) {
	b, err := os.ReadFile(path)
	check(err)
	check(json.Unmarshal(b, into))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
