// searchread checks how well messy searches are turned into filters: the rules, and
// Haiku if ANTHROPIC_API_KEY is set (20 short calls, well under a cent).
//
//	go run ./cmd/searchread
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/mertmetin/listing-alerts/internal/homesearch"
)

var places = []string{"Ottawa", "Centretown", "Vanier", "Kanata", "Orleans", "Barrhaven", "Westboro", "Toronto", "Leslieville", "Annex", "Hamilton", "Durand"}

func main() {
	var cases []struct {
		Site, Text string
		Filters    homesearch.Filters
	}
	b, err := os.ReadFile("internal/homesearch/testdata/messy.json")
	if err == nil {
		err = json.Unmarshal(b, &cases)
	}
	if err != nil {
		log.Fatal(err)
	}
	readers := []string{"rules"}
	h := &homesearch.Haiku{Key: os.Getenv("ANTHROPIC_API_KEY")}
	if h.Key != "" {
		readers = append(readers, "haiku")
	}
	right, took := map[string]int{}, map[string]time.Duration{}
	for _, c := range cases {
		fmt.Printf("%s\n", c.Text)
		for _, r := range readers {
			start := time.Now()
			q := homesearch.Parse(c.Text, homesearch.Sites[c.Site], places)
			if r == "haiku" {
				start = time.Now()
				if q, err = h.Read(context.Background(), c.Text, homesearch.Sites[c.Site]); err != nil {
					fmt.Println("   haiku failed:", err)
					continue
				}
			}
			took[r] += time.Since(start)
			for _, p := range places {
				if strings.EqualFold(p, q.Filters.Place) {
					q.Filters.Place = p
				}
			}
			sort.Strings(q.Filters.Types)
			sort.Strings(c.Filters.Types)
			if len(q.Filters.Types) == 0 {
				q.Filters.Types = nil
			}
			mark := "wrong"
			if reflect.DeepEqual(q.Filters, c.Filters) {
				mark = "right"
				right[r]++
			}
			fmt.Printf("   %-5s %s %+v %q\n", r, mark, q.Filters, q.Wishes)
		}
	}
	for _, r := range readers {
		fmt.Printf("%s: %d of %d fully right, %s each\n", r, right[r], len(cases), (took[r] / time.Duration(len(cases))).Round(time.Microsecond))
	}
}
