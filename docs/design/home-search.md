# Home search (not connected yet)

Type "bright 2 bed under 2600, good for working from home" and get ranked homes. So hotrentals.ca, mertmetin.ca and
homestock.ca can share one search. The code is in `internal/homesearch` (`internal/search` is saved-search matching).
Go, standard library only. **Nothing in production uses it yet, and all its test listings are made up.**

## Try it

```bash
go test -race ./internal/homesearch
go run ./cmd/searcheval          # the 50 test searches, offline
go run ./cmd/searchdemo          # http://127.0.0.1:8080
```

For a live model on your own machine:

```bash
cd embedder && npm install && node server.mjs
EMBED_URL=http://127.0.0.1:8090/v1/embeddings go run ./cmd/searchdemo
```

## Routes

`POST /v1/search` with `{"query": "...", "limit": 20}` returns the filters it understood, the wishes it
ranked by, the total, and listing keys with scores and reasons. Reasons are sentences copied from the listing.

`GET /v1/listings/{key}/similar` returns up to 6 listings near in price and size, closest in description.

The site comes from the API key (`Authorization: Bearer ...`), never from the request.

| Site | Can search |
|---|---|
| hotrentals | Rentals, all of Ontario |
| mertmetin | Sale (default) and rent, Ottawa |
| homestock | Sale, all of Ontario |

## How it works

1. Claude Haiku (`haiku.go`) turns the sentence into hard filters and softer wishes, when `ANTHROPIC_API_KEY` is set.
   Only the typed sentence is sent, never a listing, and repeats are remembered. Its answer is checked, and the rules in
   `parse.go` take over if it is slow (2 seconds), down or makes no sense. `read_by` says which one it was. Asks about who may live there
   ("adults only", "no kids") are taken out and reported in `ignored`, never used.
2. `sites.go` and the filters pick the listings. Only active IDX listings with internet display allowed
   get through; an unknown feed counts as not allowed.
3. `rank.go` combines keywords (BM25) and embeddings. Each wish is matched to the listing's best sentence.
4. If the embedder is down or takes over 0.8 seconds, results are ranked by keywords (`mode` says so).

5. `photos.go` adds photos. A wish that can be seen ("kitchen with an island") is compared with the listing's
   first 8 photos, and the answer says which photo matched. Wishes that can't be seen ("near the train") never
   use photos. If the photo service is down, search goes on without it.

A listing is embedded once, sentence by sentence, in the background. A price change doesn't redo it.

## Results on made-up listings

600 listings, 50 searches, `go run ./cmd/searcheval`:

| Ranking | nDCG@10 | Top 5 that fit fully |
|---|---|---|
| Filters only, newest first | 0.272 | 20% |
| Keywords | 0.507 | 46% |
| Embeddings | 0.586 | 53% |
| Both | 0.596 | 55% |

Read these with care. The listings, searches and right answers were all written by the same author, and
sentence-reading mistakes were fixed after a first run on these same searches. Both is only slightly ahead of
embeddings alone. The model (Universal Sentence Encoder, 2018) is weak on one-word wishes: "bright" still finds
"Bright red front door". Try a newer model first: `go run ./cmd/searcheval -embed URL -model NAME`.

## Photo search

`embedder/photos.py` is a small separate service. It runs CLIP (ViT-B/32) on a normal processor. The model file is
[vit_b_32-quickgelu-laion400m_e32](https://github.com/mlfoundations/open_clip/releases/tag/v0.2-weights) from the
OpenCLIP project. It's in an old format: convert it once, on a machine you trust, by loading it and saving its
`state_dict` (without the `module.` prefix) with `torch.save`.

```bash
cd embedder && pip install -r requirements.txt
PHOTO_MODEL=clip.pt PHOTO_HOSTS=your.photo.host python photos.py
PHOTOS_URL=http://127.0.0.1:8091 LISTINGS=your.json go run ./cmd/searchdemo
```

Tried on 2,140 real photos of 535 homes (Ahmed and Moustafa, 2016, "House price estimation from visual and textual
features"; not included here, check its terms before publishing any):

- Told kitchen, bedroom, bathroom and outside apart 99.4% of the time.
- About 0.04 seconds per photo on 2 processor cores.
- By eye, "kitchen with an island", "hardwood floors" and "a dark room" were right in all of the top 8.
- Weak: "fireplace" (its one match above the cut-off was a stone range surround) and "swimming pool" (a pond and a
  fountain came up before the cut-off was added; with it, some real pools may be missed).

### What photos are for

Agents nearly always mention the big selling points, like a pool or a fireplace. So the listing's own words and
fields come first, and photos are the backup for when something was left out. They help most with what agents
rarely write down: how bright it is, white or wood cabinets, an island, the kind of floor.

- A photo match can move a home up. It never removes a home, and never overrules what the listing says.
- Show it as a hint ("may have a pool, see photo 4"), not as a fact.
- Useful later: tell the listing agent when photos show something the description leaves out.

What came back on the 535 test homes, using photos only (counts are within the top 50 results):

| Search | Passed the filters | Result |
|---|---|---|
| 3 bed house with a swimming pool | 407 | 2 photo matches, both real pools |
| kitchen with an island under 700 | 395 | Top 8 nearly all show an island or breakfast counter |
| modern white kitchen | 535 | 15 matches, top 8 mostly white kitchens |
| bright bedroom with large windows, hardwood floors | 535 | Mostly bright, one dark, several with carpet |
| fireplace | 535 | 1 match, wrong |
| near the train, low condo fees | 535 | Photos not used, as intended |

The cut-off (`LookAt`, 0.25) was picked by looking at those same photos. Check it on your own.
Photos can flatter a home and may be virtually staged: say "in photo 3", never "this home is bright".

## Reading messy searches

`go run ./cmd/searchread` tries 20 untidy searches ("2 grand", typos, Turkish, French). Set `ANTHROPIC_API_KEY` to compare
Haiku with the rules. The rules got 5 of 20 right at first; two bad mistakes were then fixed. **Haiku has not been
run yet**: its code is tested against a stand-in, not the real API.

To compare embedding models and publish the results, see [BENCHMARK.md](search-benchmark.md).

## Connecting it

1. Fill the index from the hub's tables at start, then `Put` and `Remove` on each change.
2. Pass the real feed for each record ("idx" or "vow"). This matters: the hub also follows the VOW feed.
3. Serve the routes from `internal/api` behind `s.auth`, not `homesearch.API`, which is for the demo.
4. Compare filter results with the search box hotrentals.ca has today before switching it over, or keep that
   parser and hand its filters to `Engine.Run`.
5. Run `EmbedSome` in its own loop, away from alerts. Store vectors so a restart doesn't embed everything again.
6. Pass the hub's `photos` links in `Listing.Photos`, and run `EmbedPhotosSome` in its own slower loop, up to 16
   listings at a time.
7. Before real listings or photos go to a hosted model, check that the PropTx agreement allows it.
8. Redo the 50 searches from real ones, with personal details removed.
9. Measure memory first. The server has 4 GB, about 1.1 GB in use. 80,000 listings with 8 sentences and 512 numbers
   each is about 1.3 GB of vectors before any model or photos, too much to hold as they are. Keep one byte per number
   (about 330 MB), or only the listings the sites need, and give the models their own memory limit or machine.

Not done yet: distances to transit and schools, saved vectors, GraphQL.
