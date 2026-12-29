package homesearch

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Filters are the hard limits found in a sentence. Zero means "not asked".
type Filters struct {
	Rent     bool     `json:"rent"`
	MinPrice int      `json:"min_price,omitempty"`
	MaxPrice int      `json:"max_price,omitempty"`
	MinBeds  int      `json:"min_beds,omitempty"`
	Studio   bool     `json:"studio,omitempty"`
	MinBaths int      `json:"min_baths,omitempty"`
	Types    []string `json:"types,omitempty"`
	Place    string   `json:"place,omitempty"`
	Pets     bool     `json:"pets,omitempty"`
	Parking  int      `json:"parking,omitempty"`
}

// Query is a sentence, understood.
type Query struct {
	Filters Filters  `json:"filters"`
	Wishes  []string `json:"wishes"`            // ranked by meaning: "bright", "quiet street"
	Avoid   []string `json:"avoid,omitempty"`   // "no carpet"
	Ignored []string `json:"ignored,omitempty"` // asks about who may live there; never acted on
}

var (
	money   = `\$?\s*(\d[\d,]*(?:\.\d+)?)\s*(k|m|grand|thousand|mil|million)?\b`
	between = regexp.MustCompile(`\b(?:between|from)\s+` + money + `\s*(?:and|to|-)\s*` + money)
	most    = regexp.MustCompile(`\b(?:under|below|less than|max(?:imum)?(?: of)?|(?:not|don't|dont|won't|wont|can't|cant)(?: [a-z]+){0,4} more than|up to|at most|no more than|budget(?: of| is)?)\s+` + money + `(?:\s*(?:/|per|a)\s*month)?`)
	least   = regexp.MustCompile(`\b(?:over|above|more than|at least|min(?:imum)?(?: of)?|starting at)\s+` + money + `(?:\s*(?:/|per|a)\s*month)?`)
	around  = regexp.MustCompile(`\b(?:around|about|roughly)\s+` + money + `(?:\s*(?:/|per|a)\s*month)?`)
	plain   = regexp.MustCompile(`\$\s*(\d[\d,]*(?:\.\d+)?)\s*(k|m|grand|thousand|mil|million)?\b(?:\s*(?:/|per|a)\s*month)?`)

	number = `(\d+|one|two|three|four|five|six)`
	beds   = regexp.MustCompile(`\b(?:at least\s+)?` + number + `\s*\+?\s*(?:or more\s+)?-?\s*(?:bed(?:room)?s?|br|bdrms?)\b`)
	baths  = regexp.MustCompile(`\b(?:at least\s+)?` + number + `\s*\+?\s*(?:or more\s+)?-?\s*(?:full\s+)?(?:bath(?:room)?s?|ba)\b`)
	studio = regexp.MustCompile(`\b(?:studio|bachelor)(?:\s+(?:apartment|unit))?\b`)
	cars   = regexp.MustCompile(`\b(?:` + number + `\s+)?(?:parking(?:\s+(?:spots?|spaces?))?|car garage)\b`)
	petAsk = regexp.MustCompile(`\b(?:pets?[- ]friendly|pets? (?:ok|okay|allowed|welcome)|(?:allows?|accepts?) (?:pets?|dogs?|cats?)|(?:dogs?|cats?)[- ](?:friendly|ok|okay|allowed|welcome)|(?:with|for|have) (?:my |a |an |our |two )?(?:big |large |small )?(?:dogs?|cats?|pets?))\b`)
	rentIt = regexp.MustCompile(`\b(?:for rent|to rent|rentals?|renting|for lease|to lease)\b`)
	saleIt = regexp.MustCompile(`\b(?:for sale|to buy|buying|purchase)\b`)

	// Asks about who lives there, not about the home. Ontario's Human Rights
	// Code covers these, so they are taken out and reported, never used.
	people = regexp.MustCompile(`\b(?:no (?:kids|children|families|students|immigrants|seniors)|(?:adults?|singles|couples|families|females?|males?|women|men|[a-z]+ (?:people|tenants|families|neighbou?rs)) only|only (?:adults|singles|females?|males?|women|men|[a-z]+ (?:people|tenants|families)))\b`)
	// Only things people really rule out. "No street noise" and "no rear
	// neighbours" are wishes, and stay whole.
	avoid = regexp.MustCompile(`\b(?:no|not|without|avoid)\s+(?:an?\s+|in an?\s+|the\s+)?(carpet|basement|stairs|smoking|pool|electric)(?:\s+(?:units?|apartments?|suites?|floors?|heat(?:ing)?))?\b`)

	split  = regexp.MustCompile(`\s*(?:[,;.]|\band\b|\bwith\b|\bbut\b|\bplus\b)\s*`)
	filler = map[string]bool{}
	spaces = regexp.MustCompile(`\s+`)
	// "Kitchen with an island" is one wish, and "condo fees" isn't a home type.
	roomWith = regexp.MustCompile(`\b(kitchen|bathroom|bedroom|living room|yard|backyard|basement) with\b`)
	fees     = regexp.MustCompile(`\bcondo fees?\b`)

	kinds = []struct {
		re   *regexp.Regexp
		kind []string
	}{
		{regexp.MustCompile(`\btown\s?(?:house|home)s?\b|\brow (?:house|home)s?\b`), []string{"townhouse"}},
		{regexp.MustCompile(`\bsemi(?:[- ]detached)?s?\b`), []string{"semi"}},
		{regexp.MustCompile(`\b(?:duplex|triplex|fourplex|multiplex)(?:es)?\b`), []string{"multi"}},
		{regexp.MustCompile(`\b(?:condos?|condominiums?|apartments?|apt|flat)\b`), []string{"condo"}},
		{regexp.MustCompile(`\b(?:detached(?: houses?| homes?)?|houses?|bungalows?)\b`), []string{"house"}},
	}
	words = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6}
)

func init() {
	for _, w := range strings.Fields("i i'm im we we're me my our am are is be want wants need needs looking look find show searching " +
		"search please something somewhere a an the that which it has have having in at to of on for place unit units listing " +
		"listings would like really very month per nice good great ideal perfect home homes") {
		filler[w] = true
	}
}

// trim drops filler from both ends only, so "work from home", "in-law suite"
// and "home office" stay whole.
func trim(part string) string {
	w := strings.Fields(part)
	for len(w) > 0 && filler[w[0]] && !(w[0] == "home" && len(w) > 1) {
		w = w[1:]
	}
	for len(w) > 0 && filler[w[len(w)-1]] && !(len(w) > 1 && w[len(w)-1] == "home") {
		w = w[:len(w)-1]
	}
	return strings.Join(w, " ")
}

// Parse reads a sentence for one site. places are the cities and
// neighbourhoods that exist in the index, so "in Kanata" is only a place when
// there is such a place.
func Parse(text string, site Site, places []string) Query {
	q := Query{Filters: Filters{Rent: site.RentDefault}, Wishes: []string{}}
	f := &q.Filters
	s := " " + strings.ToLower(strings.NewReplacer("’", "'", "–", "-").Replace(text)) + " "

	take := func(re *regexp.Regexp, use func(m []string)) {
		s = re.ReplaceAllStringFunc(s, func(hit string) string {
			use(re.FindStringSubmatch(hit))
			return " , "
		})
	}

	take(people, func(m []string) { q.Ignored = append(q.Ignored, strings.TrimSpace(m[0])) })

	if site.Rent && rentIt.MatchString(s) {
		f.Rent = true
	} else if site.Sale && saleIt.MatchString(s) {
		f.Rent = false
	}
	take(rentIt, func([]string) {})
	take(saleIt, func([]string) {})

	// Beds and baths before prices: "at least 2 beds" is not a price.
	take(beds, func(m []string) { f.MinBeds = count(m[1]) })
	take(baths, func(m []string) { f.MinBaths = count(m[1]) })
	take(studio, func([]string) { f.Studio = true })

	price := func(n, unit string) int { return amount(n, unit, f.Rent) }
	take(between, func(m []string) {
		// "between 500 and 700k": the unit belongs to both.
		if m[2] == "" {
			m[2] = m[4]
		}
		f.MinPrice, f.MaxPrice = price(m[1], m[2]), price(m[3], m[4])
	})
	take(most, func(m []string) { f.MaxPrice = price(m[1], m[2]) })
	take(least, func(m []string) { f.MinPrice = price(m[1], m[2]) })
	take(around, func(m []string) {
		p := price(m[1], m[2])
		f.MinPrice, f.MaxPrice = p*85/100, p*110/100
	})
	take(plain, func(m []string) {
		if f.MaxPrice == 0 {
			f.MaxPrice = price(m[1], m[2])
		}
	})

	take(petAsk, func([]string) { f.Pets = true })
	take(cars, func(m []string) { f.Parking = max(1, count(m[1])) })

	// Longest name first, so "Kanata Lakes" wins over "Kanata".
	sorted := append([]string(nil), places...)
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })
	for _, p := range sorted {
		re := regexp.MustCompile(`\b(?:in |near |around )?` + regexp.QuoteMeta(strings.ToLower(p)) + `\b`)
		if re.MatchString(s) {
			f.Place = p
			s = re.ReplaceAllString(s, " , ")
			break
		}
	}

	s = roomWith.ReplaceAllString(fees.ReplaceAllString(s, "monthly fees"), "$1 w/")
	take(avoid, func(m []string) { q.Avoid = append(q.Avoid, m[1]) })
	for _, k := range kinds {
		take(k.re, func([]string) { f.Types = addAll(f.Types, k.kind) })
	}

	for _, part := range split.Split(s, -1) {
		part = trim(strings.Trim(spaces.ReplaceAllString(part, " "), " -'\"!?:"))
		if len(part) >= 3 {
			q.Wishes = append(q.Wishes, strings.ReplaceAll(part, " w/", " with"))
		}
	}
	return q
}

func count(s string) int {
	if n, ok := words[s]; ok {
		return n
	}
	n, _ := strconv.Atoi(s)
	return n
}

// amount reads a price. On a homes-for-sale search "under 700" means $700,000.
func amount(n, unit string, rent bool) int {
	v, _ := strconv.ParseFloat(strings.ReplaceAll(n, ",", ""), 64)
	switch unit {
	case "k", "grand", "thousand":
		v *= 1e3
	case "m", "mil", "million":
		v *= 1e6
	default:
		if !rent && v < 10 {
			v *= 1e6 // "under 1.2"
		} else if !rent && v < 10000 {
			v *= 1e3
		} else if rent && v < 10 {
			v *= 1e3 // nobody rents for $2
		}
	}
	return int(v + 0.5)
}

func addAll(have, more []string) []string {
	for _, m := range more {
		found := false
		for _, h := range have {
			found = found || h == m
		}
		if !found {
			have = append(have, m)
		}
	}
	return have
}

// Match says whether a listing passes every hard filter.
func (f Filters) Match(l *Listing) bool {
	if l.ForRent != f.Rent ||
		(f.MinPrice > 0 && l.Price < f.MinPrice) ||
		(f.MaxPrice > 0 && l.Price > f.MaxPrice) ||
		(f.Studio && l.Beds != 0) ||
		l.Beds < f.MinBeds || l.Baths < f.MinBaths || l.Parking < f.Parking ||
		(f.Pets && l.Pets == "no") {
		return false
	}
	if f.Place != "" && !strings.EqualFold(l.City, f.Place) && !strings.EqualFold(l.Region, f.Place) {
		return false
	}
	if len(f.Types) == 0 {
		return true
	}
	for _, t := range f.Types {
		if l.Type == t {
			return true
		}
	}
	return false
}
