/* Mandarim Lab Standalone PWA Service Worker (GitHub Pages + Direct Supabase Audio Cache) */
const SHELL_CACHE = "mlab-pwa-shell-v3";
const AUDIO_CACHE = "mlab-audio-v1";

const PRECACHE_URLS = [
  "./",
  "./index.html",
  "./manifest.webmanifest",
  "./app.css",
  "./js/config.js",
  "./js/idb.js",
  "./js/fsrs.js",
  "./js/supabase.js",
  "./js/writing.js",
  "./js/dictionary.js",
  "./js/games.js",
  "./js/app.js",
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
      .then((cache) => cache.addAll(PRECACHE_URLS))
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

  // Never cache Supabase Auth or PostgREST RPC/data requests
  if (url.pathname.includes("/auth/v1/") || url.pathname.includes("/rest/v1/")) {
    return;
  }

  // Cache-First for Supabase Storage .mp3 audio files (cross-origin)
  if (
    url.pathname.includes("/storage/v1/object/public/") &&
    url.pathname.toLowerCase().endsWith(".mp3")
  ) {
    event.respondWith(
      caches.open(AUDIO_CACHE).then(async (cache) => {
        const hit = await cache.match(req);
        if (hit) return hit;
        const net = await fetch(req);
        if (net && (net.ok || net.type === "opaque")) {
          cache.put(req, net.clone());
        }
        return net;
      })
    );
    return;
  }

  // Handle same-origin static assets & shell inside GitHub Pages subpath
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

  // Runtime config.js uses Network-First so setup changes apply when online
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
