// Filter state of a Transaction list: what the User picked, kept in the URL so a list survives a reload.
import type { operations } from '#lib/api/schema.js';

export type TransactionQuery = NonNullable<operations['listTransactions']['parameters']['query']>;

export type TransactionFilters = {
	/** First date included, YYYY-MM-DD, or empty. */
	from: string;
	/** Last date included, YYYY-MM-DD, or empty. */
	to: string;
	/** A category id, or empty for every category. */
	categoryId: string;
	/** Only lines with no category (Transfer legs excluded). */
	uncategorised: boolean;
	/** The lines a figure counts: the User's own, or a Household's Shared ones. Empty for every visible line. */
	owner: '' | 'me' | 'shared';
	/** Only inflows or only outflows. */
	sign: '' | 'in' | 'out';
	/** Leaves out Transfers and Settlement payments. */
	noTransfers: boolean;
	/** Words, or an amount, to find. */
	q: string;
	tag: string;
	accountId: string;
};

export const EMPTY_FILTERS: TransactionFilters = {
	from: '',
	to: '',
	categoryId: '',
	uncategorised: false,
	owner: '',
	sign: '',
	noTransfers: false,
	q: '',
	tag: '',
	accountId: ''
};

const DATE = /^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$/;

/** Reads the filters from URL search params, dropping malformed values. */
export function filtersFromParams(params: Pick<URLSearchParams, 'get'>): TransactionFilters {
	const date = (k: string) => {
		const v = params.get(k) ?? '';
		return DATE.test(v) ? v : '';
	};
	const one = <T extends string>(k: string, values: T[]): T | '' =>
		values.find((v) => v === params.get(k)) ?? '';
	return {
		from: date('from'),
		to: date('to'),
		categoryId: params.get('category') ?? '',
		uncategorised: params.get('uncategorised') === '1',
		owner: one('owner', ['me', 'shared']),
		sign: one('sign', ['in', 'out']),
		noTransfers: params.get('transfers') === '0',
		q: (params.get('q') ?? '').slice(0, 200),
		tag: (params.get('tag') ?? '').slice(0, 200),
		accountId: params.get('account') ?? ''
	};
}

/** Writes the filters into a copy of params; cleared filters are removed, other params kept. */
export function filtersToParams(
	filters: TransactionFilters,
	params: { toString(): string } = ''
): URLSearchParams {
	const out = new URLSearchParams(params.toString());
	const set = (k: string, v: string) => (v ? out.set(k, v) : out.delete(k));
	set('from', filters.from);
	set('to', filters.to);
	set('category', filters.categoryId);
	set('uncategorised', filters.uncategorised ? '1' : '');
	set('owner', filters.owner);
	set('sign', filters.sign);
	set('transfers', filters.noTransfers ? '0' : '');
	set('q', filters.q.trim());
	set('tag', filters.tag);
	set('account', filters.accountId);
	return out;
}

/** Whether the date range is usable: both dates well formed (or empty) and from not after to. */
export function validRange(filters: TransactionFilters): boolean {
	if (filters.from && !DATE.test(filters.from)) return false;
	if (filters.to && !DATE.test(filters.to)) return false;
	return !(filters.from && filters.to && filters.from > filters.to);
}

/** Whether any filter is set. */
export function isFiltered(filters: TransactionFilters): boolean {
	return Object.values(filters).some(Boolean);
}

/**
 * The query of GET /transactions for one page: the scope (one Account, or one Household), the filters and the
 * cursor of the previous page. Empty values are left out.
 */
export function transactionQuery(
	scope: { accountId?: string; householdId?: string },
	filters: TransactionFilters,
	cursor?: string,
	limit = 50
): TransactionQuery {
	const q: TransactionQuery = { limit };
	if (scope.accountId) q.accountId = scope.accountId;
	else if (scope.householdId) q.householdId = scope.householdId;
	if (filters.from) q.from = filters.from;
	if (filters.to) q.to = filters.to;
	if (filters.categoryId) q.categoryId = filters.categoryId;
	if (filters.uncategorised) q.uncategorised = true;
	if (filters.owner) q.owner = filters.owner;
	if (filters.sign) q.sign = filters.sign;
	if (filters.noTransfers) q.excludeTransfers = true;
	if (filters.q.trim()) q.q = filters.q.trim();
	if (filters.tag) q.tag = filters.tag;
	if (filters.accountId && !scope.accountId) q.accountId = filters.accountId;
	if (cursor) q.cursor = cursor;
	return q;
}
