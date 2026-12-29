"""Photo embedder: turns listing photos, and words, into vectors in one space (CLIP).

    pip install -r requirements.txt
    PHOTO_MODEL=clip.pt PHOTO_HOSTS=photos.example.com python photos.py

POST /photos {"urls": [...]}  -> {"vectors": [[...], null, ...]}   null: couldn't read it
POST /words  {"texts": [...]} -> {"vectors": [[...], ...]}

It listens on this machine only, and only fetches from the hosts in PHOTO_HOSTS.
Photos are read, turned into numbers and forgotten; nothing is saved.
"""
import io
import json
import os
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Lock
from urllib.parse import urlsplit

import open_clip
import torch
from PIL import Image

HOSTS = {h.strip() for h in os.environ.get("PHOTO_HOSTS", "").split(",") if h.strip()}
MAX_BYTES = 15_000_000
NAME = "ViT-B-32-quickgelu"
Image.MAX_IMAGE_PIXELS = 60_000_000

model, _, prepare = open_clip.create_model_and_transforms(NAME, pretrained=None)
# weights_only: a model file can't run code while it loads.
model.load_state_dict(torch.load(os.environ["PHOTO_MODEL"], map_location="cpu", weights_only=True))
model.eval()
words = open_clip.get_tokenizer(NAME)
one_at_a_time = Lock()


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):  # a redirect could lead to a host that isn't allowed
        return None


opener = urllib.request.build_opener(NoRedirect)


def fetch(url):
    try:
        parts = urlsplit(url)
        if parts.scheme not in ("http", "https") or parts.netloc not in HOSTS:
            return None
        with opener.open(url, timeout=10) as r:
            data = r.read(MAX_BYTES + 1)
        if len(data) > MAX_BYTES:
            return None
        return prepare(Image.open(io.BytesIO(data)).convert("RGB"))
    except Exception:
        return None


@torch.no_grad()
def embed_photos(urls):
    with ThreadPoolExecutor(8) as pool:
        pictures = list(pool.map(fetch, urls))
    out = [None] * len(urls)
    good = [i for i, p in enumerate(pictures) if p is not None]
    for start in range(0, len(good), 16):
        part = good[start:start + 16]
        with one_at_a_time:
            vecs = model.encode_image(torch.stack([pictures[i] for i in part])).tolist()
        for i, v in zip(part, vecs):
            out[i] = v
    return out


@torch.no_grad()
def embed_words(texts):
    with one_at_a_time:
        return model.encode_text(words(["a photo of a home: " + t for t in texts])).tolist()


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        try:
            size = int(self.headers.get("Content-Length", 0))
            body = json.loads(self.rfile.read(min(size, 1_000_000)))
            if self.path == "/photos":
                out = embed_photos([str(u) for u in body["urls"][:128]])
            elif self.path == "/words":
                out = embed_words([str(t)[:200] for t in body["texts"][:32]])
            else:
                return self.reply(404, {"error": "no such route"})
            self.reply(200, {"vectors": out})
        except (KeyError, ValueError, TypeError):
            self.reply(400, {"error": "bad request"})

    def reply(self, code, data):
        raw = json.dumps(data).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    print("photo embedder on http://127.0.0.1:8091, photos from:", ", ".join(HOSTS) or "nowhere (set PHOTO_HOSTS)", flush=True)
    ThreadingHTTPServer(("127.0.0.1", 8091), Handler).serve_forever()
