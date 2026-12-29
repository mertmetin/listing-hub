// searchdemo runs the search API on the made-up listings, to try it out.
//
//	go run ./cmd/searchdemo
//	curl -s localhost:8080/v1/search -H "Authorization: Bearer la_hotrentals_demo" \
//	  -d '{"query":"bright 2 bed under 2600, good for working from home","limit":3}'
//
// Set EMBED_URL (and EMBED_MODEL, EMBED_KEY) for a live model. Without it, only
// the test searches have vectors, and anything else is ranked by keywords.
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/mertmetin/listing-alerts/internal/homesearch"
)

func main() {
	saved := &homesearch.Saved{}
	if err := saved.Load("internal/homesearch/testdata/vectors.json"); err != nil {
		log.Fatal(err)
	}
	if u := os.Getenv("EMBED_URL"); u != "" {
		saved = &homesearch.Saved{Max: 50000, Next: homesearch.HTTPEmbedder{URL: u, Model: os.Getenv("EMBED_MODEL"), Key: os.Getenv("EMBED_KEY")}}
	}

	from := "internal/homesearch/testdata/listings.json"
	if p := os.Getenv("LISTINGS"); p != "" {
		from = p // same format, with an optional "Photos" list of links
	}
	b, err := os.ReadFile(from)
	if err != nil {
		log.Fatal(err)
	}
	var records []map[string]any
	if err := json.Unmarshal(b, &records); err != nil {
		log.Fatal(err)
	}
	x := homesearch.NewIndex()
	for _, r := range records {
		l := homesearch.FromRecord(r, "idx")
		if links, ok := r["Photos"].([]any); ok {
			for _, u := range links {
				if s, ok := u.(string); ok {
					l.Photos = append(l.Photos, s)
				}
			}
		}
		x.Put(l)
	}

	// Vectors are made in the background; searches work from the first second.
	go func() {
		for {
			left, err := x.EmbedSome(context.Background(), saved, 50)
			if err != nil {
				log.Print("embedding, will retry: ", err)
			}
			if err != nil || left == 0 {
				time.Sleep(5 * time.Second)
			}
		}
	}()

	engine := &homesearch.Engine{Index: x, Embed: saved, ReasonAt: 0.55}
	if k := os.Getenv("ANTHROPIC_API_KEY"); k != "" {
		engine.Reader = &homesearch.Haiku{Key: k}
		log.Print("searches are read by Haiku, with the rules as backup")
	}
	if u := os.Getenv("PHOTOS_URL"); u != "" {
		look := homesearch.HTTPPhotos{URL: u}
		engine.Look, engine.LookAt = look, 0.25
		go func() {
			for {
				left, err := x.EmbedPhotosSome(context.Background(), look, 4)
				if err != nil {
					log.Print("photos, will retry: ", err)
				}
				if err != nil || left == 0 {
					time.Sleep(5 * time.Second)
				}
			}
		}()
	}

	api := &homesearch.API{
		Engine: engine,
		Keys:   map[[32]byte]string{},
		OnSearch: func(site string, a homesearch.Answer, took time.Duration) {
			log.Printf("%s: %d matches, %s, %s", site, a.Total, a.Mode, took.Round(time.Microsecond))
		},
	}
	for site := range homesearch.Sites {
		api.Keys[homesearch.HashKey("la_"+site+"_demo")] = site // demo keys, for made-up data only
	}
	mux := http.NewServeMux()
	api.Routes(mux)
	srv := &http.Server{Addr: "127.0.0.1:8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second}
	log.Printf("%d made-up listings on http://%s", x.Len(), srv.Addr)
	log.Fatal(srv.ListenAndServe())
}
