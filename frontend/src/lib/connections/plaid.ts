// Plaid Link, loaded from Plaid's CDN only when a User starts linking a bank (never on page load).

const LINK_SCRIPT = 'https://cdn.plaid.com/link/v2/stable/link-initialize.js';

type Handler = {
	open(): void;
	destroy(): void;
};
type PlaidGlobal = {
	create(config: {
		token: string;
		onSuccess: (publicToken: string) => void;
		onExit: (err: { error_code?: string } | null) => void;
	}): Handler;
};

declare global {
	interface Window {
		Plaid?: PlaidGlobal;
	}
}

let loading: Promise<PlaidGlobal> | null = null;

function loadLink(): Promise<PlaidGlobal> {
	if (window.Plaid) return Promise.resolve(window.Plaid);
	loading ??= new Promise<PlaidGlobal>((resolve, reject) => {
		const s = document.createElement('script');
		s.src = LINK_SCRIPT;
		s.async = true;
		s.onload = () => (window.Plaid ? resolve(window.Plaid) : reject(new Error('plaid')));
		s.onerror = () => {
			s.remove();
			loading = null; // a later click retries
			reject(new Error('plaid'));
		};
		document.head.append(s);
	});
	return loading;
}

/** How a Link session ended: a public token, the User closing it, or Plaid reporting an error. */
export type LinkOutcome =
	{ publicToken: string } | { closed: true } | { failed: true; code: string };

/** Opens Plaid Link with a link token; rejects when the script cannot be loaded. */
export async function openLink(token: string): Promise<LinkOutcome> {
	const plaid = await loadLink();
	return new Promise<LinkOutcome>((resolve) => {
		const handler = plaid.create({
			token,
			onSuccess: (publicToken) => {
				handler.destroy();
				resolve({ publicToken });
			},
			onExit: (err) => {
				handler.destroy();
				resolve(err ? { failed: true, code: err.error_code ?? '' } : { closed: true });
			}
		});
		handler.open();
	});
}
