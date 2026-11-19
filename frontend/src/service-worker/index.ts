/// <reference no-default-lib="true"/>
/// <reference lib="esnext" />
/// <reference lib="webworker" />
// Caches the app shell (built JS/CSS and static files) so the installed app opens offline.
// Read-only: only same-origin GET requests for those files are answered from the cache. /api is never cached
// and writes are never queued offline, so data always comes from the server.
import { self } from '$app/service-worker';
import { version } from '$app/env';
import { immutable, assets } from '$app/manifest';
import { asset, resolve } from '$app/paths';

const CACHE = `budgestify-${version}`;
const NON_LATIN_FONT = /\/[^/]*-(cyrillic|cyrillic-ext|greek|greek-ext|vietnamese)-[^/]*\.woff2$/;
const SHELL = resolve('/(app)');
const ASSETS = new Set([
	// immutable paths are relative to the base path, like the shell. Font subsets other than Latin are left out:
	// the browser fetches them only if a page needs those characters.
	...immutable.map((a) => SHELL + a.path).filter((p) => !NON_LATIN_FONT.test(p)),
	...assets.map((a) => asset(a.path)),
	SHELL
]);

self.addEventListener('install', (event) => {
	event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll([...ASSETS])));
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		caches
			.keys()
			.then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
	);
});

self.addEventListener('fetch', (event) => {
	const req = event.request;
	const url = new URL(req.url);
	if (
		req.method !== 'GET' ||
		url.origin !== self.location.origin ||
		url.pathname.startsWith('/api/')
	)
		return;

	if (ASSETS.has(url.pathname)) {
		event.respondWith(caches.match(url.pathname).then((hit) => hit ?? fetch(req)));
	} else if (req.mode === 'navigate') {
		// client-side route: network first, the cached shell when offline
		event.respondWith(
			fetch(req).catch(() => caches.match(SHELL).then((hit) => hit ?? Response.error()))
		);
	}
});
