// Web Push on this device (ADR 0007): the browser's PushSubscription and its server copy.
import { api } from '#lib/api/client.js';

export const pushSupported =
	typeof window !== 'undefined' &&
	'serviceWorker' in navigator &&
	'PushManager' in window &&
	'Notification' in window;

/** A base64url VAPID key as the raw bytes PushManager wants. */
export function keyBytes(b64: string): Uint8Array<ArrayBuffer> {
	const s = atob(b64.replace(/-/g, '+').replace(/_/g, '/'));
	const out = new Uint8Array(new ArrayBuffer(s.length));
	for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
	return out;
}

/** Whether sub was made with the server's current key (bytes compared). */
export function sameKey(sub: PushSubscription, publicKey: string): boolean {
	const k = sub.options.applicationServerKey;
	if (!k) return false;
	const a = new Uint8Array(k);
	const b = keyBytes(publicKey);
	return a.length === b.length && a.every((v, i) => v === b[i]);
}

/** This device's subscription, or null (also when push is unsupported or no worker is active). */
export async function deviceSubscription(): Promise<PushSubscription | null> {
	if (!pushSupported) return null;
	const reg = await navigator.serviceWorker.getRegistration();
	return (await reg?.pushManager.getSubscription()) ?? null;
}

/** Turns push off on this device: server copy first, then the browser's. Best effort. */
export async function unsubscribeDevice(): Promise<void> {
	clearMarkers();
	try {
		const sub = await deviceSubscription();
		if (!sub) return;
		await api.DELETE('/notifications/subscriptions', { body: { endpoint: sub.endpoint } });
		await sub.unsubscribe();
	} catch {
		/* offline or no worker: the server drops it with the session anyway */
	}
}

const MARKER = 'push:';

/** Remembers that userId enabled push on this device with endpoint (explicit enable only). */
export function markEnabled(userId: string, endpoint: string): void {
	try {
		localStorage.setItem(MARKER + userId, endpoint);
	} catch {
		/* private mode: no automatic re-binding after a new login */
	}
}

function clearMarkers(): void {
	try {
		for (const k of Object.keys(localStorage)) if (k.startsWith(MARKER)) localStorage.removeItem(k);
	} catch {
		/* private mode */
	}
}

/** Sends the device's subscription to the server (refreshOnly: never create or move one). */
export async function sendSubscription(
	sub: PushSubscription,
	locale: string,
	refreshOnly: boolean
): Promise<{ ok: boolean; code?: string; response: Response }> {
	const j = sub.toJSON();
	const { error, response } = await api.POST('/notifications/subscriptions', {
		body: {
			endpoint: sub.endpoint,
			keys: { p256dh: j.keys?.p256dh ?? '', auth: j.keys?.auth ?? '' },
			locale,
			refreshOnly
		}
	});
	return { ok: response.ok, code: error?.code, response };
}

/**
 * At app start: when this User enabled push on this device (marker) and the subscription still uses the
 * server's key, bind it to the current session again (a new login after an expired session).
 */
export async function rebindDevice(userId: string, locale: string): Promise<void> {
	try {
		if (!pushSupported || Notification.permission !== 'granted') return;
		const sub = await deviceSubscription();
		if (!sub || localStorage.getItem(MARKER + userId) !== sub.endpoint) return;
		const { data } = await api.GET('/notifications/vapid-public-key');
		if (!data || !sameKey(sub, data.publicKey)) return;
		await sendSubscription(sub, locale, false);
	} catch {
		/* best effort */
	}
}
