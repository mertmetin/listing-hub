package homesearch

import "strings"

// Site is what one website may search. The rules live here, on the server, and
// come from the API key, so a site can't ask for more than it is allowed.
type Site struct {
	Name        string
	Rent, Sale  bool
	RentDefault bool   // what a search means when it doesn't say
	County      string // "" for all of Ontario
}

// Sites are the known websites. Adjust here, nowhere else.
var Sites = map[string]Site{
	"hotrentals": {Name: "hotrentals", Rent: true, RentDefault: true},
	"mertmetin":  {Name: "mertmetin", Rent: true, Sale: true, County: "Ottawa"},
	"homestock":  {Name: "homestock", Sale: true},
}

// Allows says whether this site may show the listing at all. These sites'
// search pages are public, so only active IDX listings get through.
func (s Site) Allows(l *Listing) bool {
	if l.Feed != "idx" || !l.Display {
		return false
	}
	if l.Status != "Active" && l.Status != "Active Under Contract" {
		return false
	}
	if (l.ForRent && !s.Rent) || (!l.ForRent && !s.Sale) {
		return false
	}
	return s.County == "" || strings.EqualFold(s.County, l.County)
}
