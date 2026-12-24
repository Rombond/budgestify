// The single-use token of an invitation or password reset link. It goes after the `#`: a browser never sends that part,
// so the token stays out of the proxy's logs and of the Referer of what the page loads.
export type LinkToken = 'invite' | 'token';

/** The link to `page` (an absolute URL) that carries `token`. */
export function withToken(page: string, name: LinkToken, token: string): string {
	return `${page}#${name}=${encodeURIComponent(token)}`;
}

type Address = { hash: string; searchParams: { get(name: string): string | null } };

/** The token `url` carries, or ''. Links made before 2026-12-24 have it in the query: they still work. */
export function tokenOf(url: Address, name: LinkToken): string {
	return new URLSearchParams(url.hash.slice(1)).get(name) ?? url.searchParams.get(name) ?? '';
}
