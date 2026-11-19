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

// Web Push alerts (ADR 0007). The payload carries a kind, params (names only, never amounts) and a url; the text
// comes from the bundled catalogs in the language the browser subscribed with, English as fallback.
const catalogs = import.meta.glob('../../../locales/*/web.json', {
	eager: true,
	import: 'default'
}) as Record<string, Record<string, string>>;

function message(lang: string, key: string, params: Record<string, string>): string {
	const pick = (code: string) =>
		Object.entries(catalogs).find(([file]) => file.split('/').at(-2) === code)?.[1]?.[key];
	const text = pick(lang) ?? pick(lang.slice(0, 2)) ?? pick('en') ?? key;
	return text.replace(/\{(\w+)\}/g, (_, name: string) => params[name] ?? '');
}

type PushPayload = {
	kind?: string;
	tag?: string;
	params?: Record<string, string>;
	url?: string;
	lang?: string;
};

self.addEventListener('push', (event) => {
	let p: PushPayload = {};
	try {
		p = event.data?.json() ?? {};
	} catch {
		/* not JSON: show the generic text */
	}
	const kind = p.kind ?? 'test';
	const lang = p.lang ?? 'en';
	const params = p.params ?? {};
	event.waitUntil(
		self.registration.showNotification(message(lang, `push.${kind}.title`, params), {
			body: message(lang, `push.${kind}.body`, params),
			tag: p.tag,
			icon: asset('icon-192.png'),
			data: { url: p.url ?? '/' }
		})
	);
});

self.addEventListener('notificationclick', (event) => {
	event.notification.close();
	const raw = (event.notification.data as { url?: string } | undefined)?.url ?? '/';
	const url = new URL(raw, self.location.origin);
	// only ever open this app
	const target = url.origin === self.location.origin ? url.href : self.location.origin + '/';
	event.waitUntil(
		(async () => {
			// a window this worker controls first, then any window of the app
			const controlled = await self.clients.matchAll({ type: 'window' });
			const all = controlled.length
				? controlled
				: await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
			const win = all.find((w) => new URL(w.url).origin === self.location.origin);
			if (win) {
				try {
					const focused = await win.focus();
					await focused.navigate(target);
					return;
				} catch {
					/* navigate refused (uncontrolled window): open a new one */
				}
			}
			await self.clients.openWindow(target);
		})()
	);
});

// No locale is sent: the server keeps the language the page chose.
// The push service replaced this browser's subscription: carry it over, but only when the old one belongs to
// the User logged in here (a refresh-only POST of the old one succeeds), never to whoever happens to be logged in.
type SubscriptionChange = ExtendableEvent & {
	oldSubscription?: PushSubscription | null;
	newSubscription?: PushSubscription | null;
};

async function postSubscription(sub: PushSubscription, refreshOnly: boolean): Promise<boolean> {
	const j = sub.toJSON();
	const res = await fetch('/api/v1/notifications/subscriptions', {
		method: 'POST',
		credentials: 'same-origin',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({
			endpoint: sub.endpoint,
			keys: { p256dh: j.keys?.p256dh ?? '', auth: j.keys?.auth ?? '' },
			refreshOnly
		})
	});
	return res.ok;
}

self.addEventListener('pushsubscriptionchange', (e) => {
	const event = e as SubscriptionChange;
	event.waitUntil(
		(async () => {
			const old = event.oldSubscription;
			if (!old || !(await postSubscription(old, true))) return;
			let next = event.newSubscription ?? null;
			if (!next) {
				const res = await fetch('/api/v1/notifications/vapid-public-key', {
					credentials: 'same-origin'
				});
				if (!res.ok) return;
				const { publicKey } = (await res.json()) as { publicKey: string };
				const raw = atob(publicKey.replace(/-/g, '+').replace(/_/g, '/'));
				const key = new Uint8Array(new ArrayBuffer(raw.length));
				for (let i = 0; i < raw.length; i++) key[i] = raw.charCodeAt(i);
				next = await self.registration.pushManager.subscribe({
					userVisibleOnly: true,
					applicationServerKey: key
				});
			}
			await fetch('/api/v1/notifications/subscriptions', {
				method: 'DELETE',
				credentials: 'same-origin',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ endpoint: old.endpoint })
			});
			await postSubscription(next, false);
		})().catch(() => undefined)
	);
});
