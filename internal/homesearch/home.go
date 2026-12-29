// Package homesearch turns a plain sentence into ranked listings: hard filters
// first, then keywords and embeddings together. Standard library only.
package homesearch

import (
	"regexp"
	"strings"
	"time"
)

// Listing is the part of a PropTx record that search needs.
type Listing struct {
	Key      string    `json:"key"`
	Feed     string    `json:"feed"` // "idx" or "vow"; anything but "idx" never reaches a public site
	Status   string    `json:"status"`
	ForRent  bool      `json:"for_rent"`
	Display  bool      `json:"display"` // the seller allows internet display
	Price    int       `json:"price"`
	Beds     int       `json:"beds"`
	Baths    int       `json:"baths"`
	Type     string    `json:"type"` // house, townhouse, semi, condo, multi, land, other
	City     string    `json:"city"`
	Region   string    `json:"region"` // neighbourhood
	County   string    `json:"county"`
	Parking  int       `json:"parking"`
	Pets     string    `json:"pets"` // "yes", "no" or "" when the listing doesn't say
	Listed   time.Time `json:"listed"`
	Remarks  string    `json:"remarks"`
	Features []string  `json:"features,omitempty"`
	Photos   []string  `json:"photos,omitempty"` // links, in the listing's order; the hub sends them beside the record
}

// FromRecord reads a PropTx record, the format the hub sends from
// /v1/listings/changes. feed says which licence the record came under.
func FromRecord(r map[string]any, feed string) Listing {
	l := Listing{
		Key:     str(r, "ListingKey"),
		Feed:    feed,
		Status:  str(r, "StandardStatus"),
		ForRent: strings.Contains(strings.ToLower(str(r, "TransactionType")), "lease"),
		// Fail closed: no flag means don't show it.
		Display: truthy(r["InternetEntireListingDisplayYN"]),
		Price:   num(r, "ListPrice"),
		Beds:    num(r, "BedroomsTotal"),
		Baths:   num(r, "BathroomsTotalInteger"),
		Type:    kind(str(r, "PropertySubType")),
		City:    str(r, "City"),
		Region:  str(r, "CityRegion"),
		County:  str(r, "CountyOrParish"),
		Parking: num(r, "ParkingTotal"),
		Pets:    pets(list(r["PetsAllowed"])),
		Remarks: str(r, "PublicRemarks"),
	}
	l.Listed, _ = time.Parse(time.RFC3339, str(r, "OriginalEntryTimestamp"))
	for _, f := range []string{"InteriorFeatures", "ExteriorFeatures", "LaundryFeatures", "PoolFeatures"} {
		l.Features = append(l.Features, list(r[f])...)
	}
	return l
}

func kind(subType string) string {
	switch strings.ToLower(strings.TrimSpace(subType)) {
	case "detached", "detached condo", "link", "rural residential":
		return "house"
	case "att/row/townhouse", "condo townhouse":
		return "townhouse"
	case "semi-detached":
		return "semi"
	case "condo apartment", "common element condo", "co-op apartment", "co-ownership apartment", "upper level", "lower level":
		return "condo"
	case "duplex", "triplex", "fourplex", "multiplex":
		return "multi"
	case "vacant land", "land":
		return "land"
	}
	return "other"
}

func pets(values []string) string {
	s := strings.ToLower(strings.Join(values, " "))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "no") && !strings.Contains(s, "yes"):
		return "no"
	case strings.Contains(s, "yes"), strings.Contains(s, "restrict"):
		return "yes"
	}
	return ""
}

func str(r map[string]any, k string) string {
	s, _ := r[k].(string)
	return strings.TrimSpace(s)
}

func num(r map[string]any, k string) int {
	f, _ := r[k].(float64)
	return int(f)
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "y") || strings.EqualFold(t, "yes") || strings.EqualFold(t, "true")
	}
	return false
}

func list(v any) []string {
	var out []string
	switch t := v.(type) {
	case string:
		for _, p := range strings.Split(t, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	case []any:
		for _, p := range t {
			if s, ok := p.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	return out
}

var sentenceEnd = regexp.MustCompile(`[.!?;]+\s+|\n+`)

// Chunks splits a listing into sentences. One line about windows would get
// lost in the average of a long description, so each sentence is embedded alone.
func (l Listing) Chunks() []string {
	var out []string
	for _, s := range sentenceEnd.Split(l.Remarks, -1) {
		s = strings.Trim(strings.TrimSpace(s), ".!?;* ")
		if len(s) >= 8 {
			out = append(out, s)
		}
	}
	if len(l.Features) > 0 {
		out = append(out, strings.Join(l.Features, ", "))
	}
	return out
}
