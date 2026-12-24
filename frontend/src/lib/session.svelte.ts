// The logged-in User and the server's login options, shared by the auth screens and the app shell.
import { error } from '@sveltejs/kit';
import { resolve } from '$app/paths';
import { api } from '#lib/api/client.js';
import { unsubscribeDevice } from '#lib/push.js';
import type { components } from '#lib/api/schema.js';
import { t, type Key } from '#lib/i18n/index.svelte.js';

export type User = components['schemas']['User'];
export type AuthProviders = components['schemas']['AuthProviders'];

// tells the other tabs of this browser that the logged-in User changed
type SessionMessage = { userId: string | null };
const CHANNEL = 'budgestify-session';

/** A 503 for SvelteKit's error page: the server cannot be reached (offline, down, proxy error). */
function unreachable(): never {
	error(503, t('error.network'));
}

class Session {
	user = $state<User | null>(null);
	providers = $state<AuthProviders | null>(null);
	private channel: BroadcastChannel | null = null;

	/** The login options, fetched once. Throws a 503 when the server cannot be reached. */
	async loadProviders(): Promise<AuthProviders> {
		if (!this.providers) {
			const { data } = await api.GET('/auth/providers').catch(unreachable);
			if (!data) unreachable();
			this.providers = data;
		}
		return this.providers;
	}

	/** The current User, or null without a valid session (401). Throws a 503 when the server cannot be reached. */
	async loadUser(): Promise<User | null> {
		const { data, response } = await api.GET('/me').catch(unreachable);
		if (!data && response.status !== 401) unreachable();
		this.user = data ?? null;
		return this.user;
	}

	/** Records a fresh login (setup, register, login) and tells the other tabs. */
	loggedIn(user: User) {
		this.user = user;
		this.providers = null;
		this.post({ userId: user.id });
	}

	/** Ends the session. Returns false when the server did not confirm it; on success leaves the app. */
	async logout(): Promise<boolean> {
		try {
			// this device stops receiving the User's alerts before the session ends
			await unsubscribeDevice();
			const { response } = await api.POST('/auth/logout');
			if (!response.ok) return false;
		} catch {
			return false;
		}
		this.user = null;
		this.post({ userId: null });
		// a hard navigation drops every piece of the previous User's state
		location.replace(resolve('/(auth)/login'));
		return true;
	}

	/**
	 * Keeps this tab in step with the others: a login or logout elsewhere, or a session that ended while the tab
	 * was hidden, reloads the page so the guard sees the new state. Returns the cleanup function.
	 */
	watch(): () => void {
		const onChange = (userId: string | null) => {
			if (userId !== (this.user?.id ?? null)) location.reload();
		};
		const recheck = async () => {
			// only a tab that thinks it is logged in has something to verify; the auth screens re-check on load
			if (document.visibilityState !== 'visible' || !this.user) return;
			const { data, response } = await api
				.GET('/me')
				.catch(() => ({ data: undefined, response: null }));
			if (data) onChange(data.id);
			else if (response?.status === 401) onChange(null);
		};
		if ('BroadcastChannel' in window) {
			this.channel = new BroadcastChannel(CHANNEL);
			this.channel.onmessage = (e: MessageEvent<SessionMessage>) => onChange(e.data.userId);
		}
		document.addEventListener('visibilitychange', recheck);
		window.addEventListener('focus', recheck);
		return () => {
			this.channel?.close();
			this.channel = null;
			document.removeEventListener('visibilitychange', recheck);
			window.removeEventListener('focus', recheck);
		};
	}

	private post(msg: SessionMessage) {
		this.channel?.postMessage(msg);
	}
}

export const session = new Session();

// Any API call answered 401 outside these means the session ended: back to the login screen.
const NO_SESSION_EXPECTED = new Set([
	'/api/v1/me',
	'/api/v1/auth/login',
	'/api/v1/auth/register',
	'/api/v1/auth/logout',
	'/api/v1/auth/providers'
]);
api.use({
	onResponse({ request, response }) {
		if (response.status !== 401) return;
		if (NO_SESSION_EXPECTED.has(new URL(request.url, location.origin).pathname)) return;
		session.user = null;
		// a hard navigation, as at logout: the next User of this tab finds nothing of the previous one
		location.replace(resolve('/(auth)/login'));
	}
});

const KNOWN = new Set([
	'invalid_credentials',
	'login_taken',
	'invitation_required',
	'invitation_invalid',
	'recent_login_required',
	'last_login_method',
	'reset_invalid',
	'bad_request',
	'caps_exist',
	'balance_not_settled',
	'named_in_rule',
	'account_move_blocked',
	'rule_before_departure',
	'too_many_items',
	'forbidden',
	'csrf',
	'unauthorized',
	'server_busy',
	'app_code_invalid',
	'oidc_failed',
	'oidc_unavailable',
	'oidc_no_account',
	'oidc_already_linked',
	'not_found',
	'conflict',
	'currency_mismatch',
	'too_many_items',
	'login_required',
	'connector_unavailable',
	'connector_failed',
	'sync_in_progress',
	'relink_required',
	'investments_unavailable',
	'positions_from_connector',
	'connector_mismatch',
	'account_already_linked',
	'sync_timeout',
	'channels_unavailable',
	'relay_unavailable',
	'channel_failed'
]);

/** A translated message for an API error code (or a redirect ?error= code). */
export function errorMessage(code: string | undefined, response?: Response): string {
	if (code === 'rate_limited') {
		const seconds = Number(response?.headers.get('Retry-After'));
		return Number.isFinite(seconds) && seconds > 0
			? t('error.rate_limited', { seconds: Math.ceil(seconds) })
			: t('error.rate_limited_later');
	}
	if (code && KNOWN.has(code)) return t(`error.${code}` as Key);
	return t('error.generic');
}
