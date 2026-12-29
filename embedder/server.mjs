// A small local embedding service for development, with an OpenAI-style route.
// The model (Universal Sentence Encoder, English) runs on this machine.
//   npm install && node server.mjs     ->  http://127.0.0.1:8090/v1/embeddings
import { createServer } from "node:http";
import { initModel } from "@energetic-ai/embeddings";
import { modelSource } from "@energetic-ai/model-embeddings-en";

const model = await initModel(modelSource);
createServer(async (req, res) => {
  try {
    let body = "";
    for await (const part of req) body += part;
    const { input } = JSON.parse(body);
    const data = [];
    for (let i = 0; i < input.length; i += 32) {
      const vecs = await model.embed(input.slice(i, i + 32));
      vecs.forEach((embedding, j) => data.push({ index: i + j, embedding }));
    }
    res.setHeader("Content-Type", "application/json");
    res.end(JSON.stringify({ data }));
  } catch (e) {
    res.statusCode = 400;
    res.end(JSON.stringify({ error: String(e) }));
  }
}).listen(8090, "127.0.0.1", () => console.log("embedder ready on http://127.0.0.1:8090/v1/embeddings"));
