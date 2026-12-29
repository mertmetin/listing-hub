"""Make the made-up listings and the 50 test searches. No MLS data anywhere.

Each listing is built from hidden traits ("bright", "quiet"...) written in
several ways, mostly without the obvious word. The searches name traits in
renters' and buyers' words. A search's right answers are the listings that pass
its filters and have its traits. Decoys use the right word for the wrong thing.
"""
import json
import random
from pathlib import Path

random.seed(613)
OUT = Path(__file__).parent

TRAITS = {
    "bright": ["South-facing living room with floor-to-ceiling windows", "Sun pours in all afternoon", "Corner unit with oversized windows on two sides", "Skylights over the kitchen and stairs", "Sun-filled open living area"],
    "quiet": ["Tucked at the end of a cul-de-sac", "Set back from the road on a dead-end lane", "Concrete building, you will never hear the neighbours", "Peaceful tree-lined crescent", "Faces the rear courtyard, away from traffic"],
    "wfh": ["Separate den with built-in desk", "Office nook and fibre internet", "Spare room set up as a study", "Main floor office with a door that closes", "Dedicated workspace off the living room"],
    "family": ["Fenced yard and a play structure next door", "Elementary school at the end of the block", "Across from the splash pad and playground", "Finished playroom downstairs", "Daycare and two schools within walking distance"],
    "transit": ["Two minutes on foot to the LRT station", "The train to downtown stops at the corner", "Rapid bus at your doorstep", "Leave the car at home, the station is next door", "Direct bus to the university every ten minutes"],
    "reno": ["New quartz counters and stainless appliances", "Gutted and rebuilt in 2025", "Kitchen redone last year with soft-close cabinets", "Everything is new: floors, paint and fixtures", "Freshly updated bathroom with walk-in shower"],
    "nature": ["Trails and the river are across the street", "Backs onto the greenbelt with no rear neighbours", "Walk to the canal and the Arboretum", "Conservation forest behind the back fence", "Steps from the bike path along the water"],
    "inlaw": ["Lower level has its own kitchen and entrance", "Self-contained suite downstairs for parents", "Second kitchen and full bath in the basement", "Separate apartment ideal for extended family", "Main floor bedroom with ensuite for grandparents"],
    "outdoor": ["Private rooftop terrace", "Large balcony with room for a table", "Interlock patio and gas barbecue hookup", "Deck overlooking the garden", "Wraparound porch for summer evenings"],
    "storage": ["Walk-in closets in both bedrooms", "Locker included on the same floor", "Floor-to-ceiling cupboards in the hall", "Insulated shed and a big pantry", "Extra-deep closets throughout"],
}
OPPOSITE = {
    "bright": ["Basement level with small windows", "Cozy lower unit"],
    "quiet": ["On a lively main street above the shops", "In the middle of the nightlife"],
    "reno": ["Original kitchen, priced for its condition", "Needs some updating"],
    "transit": ["A car is a must out here"],
}
DECOYS = ["Bright red front door", "Quiet dishwasher", "Family-run management company", "Office on site for the superintendent", "New roof on the garage", "Natural gas heating", "Transit map in the lobby", "Outdoor hot water shutoff", "Storage heaters removed"]
FILLER = ["First and last month required", "Available immediately", "Must be seen", "Shared coin laundry", "Hydro extra", "Well-managed building", "Book your showing today", "Hardwood in the main rooms", "In-suite laundry", "Forced air heating"]
SALE_FILLER = ["Must be seen", "Book your showing today", "Hardwood in the main rooms", "Forced air heating", "Flexible closing", "Pre-listing inspection available", "Attached garage"]
PLACES = [("Ottawa", "Centretown"), ("Ottawa", "Vanier"), ("Ottawa", "Kanata"), ("Ottawa", "Orleans"), ("Ottawa", "Barrhaven"), ("Ottawa", "Westboro"), ("Toronto", "Leslieville"), ("Toronto", "Annex"), ("Hamilton", "Durand")]
SUB = {"condo": "Condo Apartment", "townhouse": "Att/Row/Townhouse", "house": "Detached", "semi": "Semi-Detached", "multi": "Duplex"}

records, truth = [], {}
for n in range(600):
    rent = n % 2 == 0
    city, region = random.choice(PLACES)
    kind = random.choice(["condo", "condo", "condo", "townhouse", "house"] if rent else ["house", "house", "townhouse", "semi", "condo", "multi"])
    beds = random.choice([0, 1, 1, 2, 2, 3]) if kind == "condo" else random.choice([2, 3, 3, 4])
    price = (1250 + beds * 420 + random.randrange(0, 900, 25)) if rent else (330 + beds * 110 + random.randrange(0, 300, 5)) * 1000
    traits = random.sample(list(TRAITS), random.choice([1, 2, 2, 3, 3, 4]))
    lines = [random.choice(TRAITS[t]) for t in traits]
    lines += [random.choice(o) for t, o in OPPOSITE.items() if t not in traits and random.random() < 0.25]
    lines += random.sample(DECOYS, random.choice([0, 1, 1])) + random.sample(FILLER if rent else SALE_FILLER, 2)
    random.shuffle(lines)
    key = f"TEST{n:05d}"
    truth[key] = sorted(traits)
    records.append({
        "ListingKey": key, "StandardStatus": "Active", "TransactionType": "For Lease" if rent else "For Sale",
        "InternetEntireListingDisplayYN": True, "ListPrice": price, "BedroomsTotal": beds, "BathroomsTotalInteger": random.choice([1, 1, 2, 3]) if beds > 1 else 1,
        "PropertySubType": SUB[kind], "City": city, "CityRegion": region, "CountyOrParish": city, "ParkingTotal": random.choice([0, 1, 1, 2]),
        "PetsAllowed": random.choice([["Yes-with Restrictions"], ["No"], []]) if rent else [],
        "OriginalEntryTimestamp": f"2026-12-{random.randrange(1, 29):02d}T{random.randrange(24):02d}:00:00Z", "PublicRemarks": ". ".join(lines) + ".",
    })

SEARCHES = [
    # hotrentals
    ("hotrentals", "bright 2 bed under 2600", ["bright"]), ("hotrentals", "sunny one bedroom in Centretown", ["bright"]),
    ("hotrentals", "lots of natural light, 2 bedrooms, Ottawa", ["bright"]), ("hotrentals", "quiet apartment in Vanier", ["quiet"]),
    ("hotrentals", "2 bed somewhere peaceful with no street noise", ["quiet"]), ("hotrentals", "apartment good for working from home", ["wfh"]),
    ("hotrentals", "home office, 2 bedrooms, under $2800", ["wfh"]), ("hotrentals", "place for a remote worker in Westboro", ["wfh"]),
    ("hotrentals", "close to public transit in Toronto", ["transit"]), ("hotrentals", "no car, need easy commute, under 2300", ["transit"]),
    ("hotrentals", "near the subway or train, 1 bed", ["transit"]), ("hotrentals", "modern renovated condo", ["reno"]),
    ("hotrentals", "2 bedroom with an updated kitchen in Kanata", ["reno"]), ("hotrentals", "newly renovated 1 bedroom under 2200", ["reno"]),
    ("hotrentals", "good for kids, 3 bedrooms", ["family"]), ("hotrentals", "family friendly townhouse near schools", ["family"]),
    ("hotrentals", "rental with a balcony or patio, pet friendly", ["outdoor"]), ("hotrentals", "outdoor space for a barbecue in Ottawa", ["outdoor"]),
    ("hotrentals", "lots of storage, 2 bed", ["storage"]), ("hotrentals", "big closets under 2500", ["storage"]),
    ("hotrentals", "close to nature and walking trails", ["nature"]), ("hotrentals", "near the water for running, 1 bedroom", ["nature"]),
    ("hotrentals", "bright and quiet 2 bed in Ottawa", ["bright", "quiet"]), ("hotrentals", "bright apartment, good for working from home", ["bright", "wfh"]),
    ("hotrentals", "quiet, work from home, under 2700", ["quiet", "wfh"]), ("hotrentals", "renovated and close to transit", ["reno", "transit"]),
    ("hotrentals", "sunny with a balcony, dogs allowed", ["bright", "outdoor"]),
    # mertmetin
    ("mertmetin", "quiet street, good for kids, under 800", ["quiet", "family"]), ("mertmetin", "house with space for my parents", ["inlaw"]),
    ("mertmetin", "in-law suite under 900k", ["inlaw"]), ("mertmetin", "multigenerational home in Orleans", ["inlaw"]),
    ("mertmetin", "3 bed near good schools and parks", ["family"]), ("mertmetin", "move-in ready, renovated, 3 bedrooms", ["reno"]),
    ("mertmetin", "home office and lots of light", ["wfh", "bright"]), ("mertmetin", "backs onto trees, no rear neighbours", ["nature"]),
    ("mertmetin", "townhouse close to the train", ["transit"]), ("mertmetin", "3 bedroom in Kanata near walking trails", ["nature"]),
    ("mertmetin", "nice backyard deck for summer dinners", ["outdoor"]), ("mertmetin", "peaceful neighbourhood, detached", ["quiet"]),
    ("mertmetin", "sunny house in Barrhaven under 1.1m", ["bright"]),
    # homestock
    ("homestock", "bright semi under 900k", ["bright"]), ("homestock", "somewhere for grandparents to live with us", ["inlaw"]),
    ("homestock", "quiet detached house close to nature", ["quiet", "nature"]), ("homestock", "new kitchen, 3 bed, Toronto", ["reno"]),
    ("homestock", "easy commute by train in Hamilton", ["transit"]), ("homestock", "house for a family with young children", ["family"]),
    ("homestock", "condo with a terrace", ["outdoor"]), ("homestock", "study for remote work, 2 bed", ["wfh"]),
    ("homestock", "plenty of cupboard space", ["storage"]), ("homestock", "bright, renovated, 3 bedrooms under 850", ["bright", "reno"]),
]
assert len(SEARCHES) == 50
OUT.mkdir(exist_ok=True)
(OUT / "listings.json").write_text(json.dumps(records, indent=1))
(OUT / "searches.json").write_text(json.dumps([{"site": s, "query": q, "traits": t} for s, q, t in SEARCHES], indent=1))
(OUT / "truth.json").write_text(json.dumps(truth, indent=0))
print(len(records), "listings,", len(SEARCHES), "searches")
