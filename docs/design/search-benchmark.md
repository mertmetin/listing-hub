# Which embedding model is best for home search?

A plan for a fair comparison that can be published. Nothing below has been run yet, except the baseline.

## The question

When people describe a home in their own words, which small, self-hosted model finds the right listings, and is it
worth it over plain keyword search?

## Models

| Model | Why | Run it with |
|---|---|---|
| None (keywords only) | The bar to beat | built in |
| Universal Sentence Encoder | Baseline, 2018 | `embedder/server.mjs` |
| Qwen3-Embedding 0.6B | Over 100 languages | Ollama `qwen3-embedding:0.6b` |
| EmbeddingGemma 300M | Made for small devices | Ollama `embeddinggemma` |
| Nomic Embed v1.5 | Lightest | Ollama `nomic-embed-text` |
| voyage-4-nano | Open weights, Apache 2.0 | Hugging Face |

```bash
go run ./cmd/searcheval -embed http://127.0.0.1:11434/v1/embeddings -model NAME -query-prefix "..." -doc-prefix "..."
```

Several models expect set words before a search or a document. Copy them from each model's own page, or it will
look worse than it is.

## Making it fair

1. **Real searches.** At least 200, with personal details removed and permission checked. Made-up ones only prove the
   code runs.
2. **Someone else judges.** Two people mark the top 10 results from every model, mixed together, without seeing which
   model found them. Report how often they agree.
3. **Decide first.** Write down the models, the score (nDCG@10) and the cut-offs before the first run. Set aside
   50 searches for tuning and never count them.
4. **Show the luck.** `eval` prints a 95% range for the gain over keywords. If it includes zero, there is no winner.
5. **Report the cost too:** speed on the same machine, memory and size.
6. **Publish the misses**, not only the wins.

## Baseline so far (made-up data, 50 searches)

| Ranking | nDCG@10 | Gain over keywords | 95% range |
|---|---|---|---|
| Keywords | 0.507 | | |
| Embeddings only (USE) | 0.586 | +0.079 | -0.010 to +0.169 |
| Both together (USE) | 0.596 | +0.089 | +0.024 to +0.156 |

So with this old model, embeddings alone can't be called better than keywords. The two together can, on this data.

## What can be published

- Yes: the code, the made-up listings, the scores, and searches with nothing personal in them.
- No: MLS text or photos. Check the PropTx agreement before even sharing scores from real listings.
- Say who wrote the data, and that some of the code was written with Claude. Haiku and Claude are made by the same
  company, which matters if the write-up compares Haiku with others.
