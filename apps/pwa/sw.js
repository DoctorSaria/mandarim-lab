/* Mandarim Lab Standalone PWA Service Worker (GitHub Pages + Direct Supabase Audio Cache) */
const SHELL_CACHE = "mlab-pwa-shell-v34";
const AUDIO_CACHE = "mlab-audio-v1";

const PRECACHE_URLS = [
  "./",
  "./index.html",
  "./manifest.webmanifest",
  "./app.css",
  "./js/audio.js",
  "./js/gamepad.js",
  "./js/pleco_context.js",
  "./js/config.js",
  "./js/idb.js",
  "./js/fsrs.js",
  "./js/supabase.js",
  "./js/learning.js",
  "./js/trad2simp.js",
  "./js/ime.js",
  "./js/writing.js",
  "./js/dictionary.js",
  "./js/games.js",
  "./js/reader.js",
  "./js/charai.js",
  "./js/tutor_prompts.js",
  "./js/tutor.js",
  "./js/app.js",
  "./js/coverage.js",
  "./js/grammar.js",
  "./js/media.js",
  "./data/frequency_corpus.json",
  "./data/grammar_course.json",
  "./data/extra_lexicon.json",
  "./config.js",
  "./wasm/wasm_exec.js",
  "./wasm/fsrs.wasm",
  "./icons/icon-192.png",
  "./icons/icon-512.png",
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(SHELL_CACHE)
      .then((cache) => cache.addAll(PRECACHE_URLS.map((url) => new Request(url, { cache: "reload" }))))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((k) => k !== SHELL_CACHE && k !== AUDIO_CACHE)
            .map((k) => caches.delete(k))
        )
      )
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;

  const url = new URL(req.url);

  if (url.pathname.includes("/auth/v1/") || url.pathname.includes("/rest/v1/")) {
    return;
  }

  if (
    url.pathname.includes("/storage/v1/object/public/") &&
    url.pathname.toLowerCase().endsWith(".mp3")
  ) {
    event.respondWith(
      caches.open(AUDIO_CACHE).then(async (cache) => {
        const hit = await cache.match(req);
        if (hit && (req.mode !== "cors" || hit.type !== "opaque")) return hit;
        const net = await fetch(req);
        if (net.status === 200 || net.type === "opaque") {
          event.waitUntil(cache.put(req, net.clone()).catch(() => {
            // A cache write failure must not interrupt audio playback.
          }));
        }
        return net;
      })
    );
    return;
  }

  if (url.origin !== self.location.origin) return;

  if (req.mode === "navigate") {
    event.respondWith(
      fetch(req)
        .then((net) => {
          if (net && net.ok) {
            caches.open(SHELL_CACHE).then((c) => c.put("./index.html", net.clone())).catch(() => {});
          }
          return net;
        })
        .catch(async () => {
          const cache = await caches.open(SHELL_CACHE);
          return (await cache.match("./index.html")) || (await cache.match("./"));
        })
    );
    return;
  }

  if (url.pathname.endsWith("/config.js")) {
    event.respondWith(
      fetch(req)
        .then((net) => {
          if (net && net.ok) {
            caches.open(SHELL_CACHE).then((c) => c.put(req, net.clone())).catch(() => {});
          }
          return net;
        })
        .catch(async () => {
          const cache = await caches.open(SHELL_CACHE);
          return cache.match(req);
        })
    );
    return;
  }

  event.respondWith(
    caches.open(SHELL_CACHE).then(async (cache) => {
      const hit = await cache.match(req);
      if (hit) return hit;
      const net = await fetch(req);
      if (net && net.ok) {
        cache.put(req, net.clone());
      }
      return net;
    })
  );
});
