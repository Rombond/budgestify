// Categorisation rules: pure helpers for the rules screen (the API call sites live in the components).
import type { components } from '#lib/api/schema.js';

export type Rule = components['schemas']['CategorisationRule'];
export type RuleInput = components['schemas']['CategorisationRuleInput'];
export type RulePreview = components['schemas']['CategorisationRulePreview'];
export type SuggestedRule = components['schemas']['SuggestedRule'];
export type RuleSign = components['schemas']['RuleSign'];

/**
 * Whether a rule with exactly "this Merchant and sign" exists in the list (the Merchant compared as the server
 * stores it: upper-cased), or one with any sign: another would never win.
 */
export function hasMerchantRule(
	rules: Pick<
		Rule,
		'merchantKey' | 'sign' | 'contains' | 'startsWith' | 'accountId' | 'amountMin' | 'amountMax'
	>[],
	merchantKey: string,
	sign: 'in' | 'out'
): boolean {
	const key = merchantKey.trim().toUpperCase();
	return rules.some(
		(r) =>
			r.merchantKey === key &&
			(r.sign === sign || r.sign === 'any') &&
			!r.contains &&
			!r.startsWith &&
			!r.accountId &&
			!r.amountMin &&
			!r.amountMax
	);
}

/** The rule ids after moving the one at `index` up (-1) or down (+1); unchanged at either end. */
export function moveRule(ids: string[], index: number, by: -1 | 1): string[] {
	const to = index + by;
	if (index < 0 || index >= ids.length || to < 0 || to >= ids.length) return ids;
	const out = [...ids];
	[out[index], out[to]] = [out[to], out[index]];
	return out;
}

/** Whether a rule has at least one condition (the server refuses a rule with none). */
export function hasCondition(r: {
	contains?: string;
	startsWith?: string;
	merchantKey?: string;
	accountId?: string;
	sign?: RuleSign;
	amountMin?: unknown;
	amountMax?: unknown;
}): boolean {
	return Boolean(
		r.contains?.trim() ||
		r.startsWith?.trim() ||
		r.merchantKey?.trim() ||
		r.accountId ||
		(r.sign && r.sign !== 'any') ||
		r.amountMin ||
		r.amountMax
	);
}

/**
 * Whether an Account may be named by a rule of this owner: a Household rule names that Household's joint
 * Accounts only, a personal rule (householdId "") the User's own personal Accounts only (the server refuses the
 * rest).
 */
export function accountFitsRule(
	account: { householdId?: string; ownerUserId?: string },
	householdId: string,
	userId: string
): boolean {
	return householdId
		? account.householdId === householdId
		: !account.householdId && account.ownerUserId === userId;
}

/**
 * The query string that opens the rule form prefilled from a line ("create a rule from this transaction"). The
 * line's Account is passed on only when the rule of the line's owner may name it.
 */
export function prefillQuery(
	tx: {
		description: string;
		accountId: string;
		householdId?: string;
		amount: { minor: string | number };
	},
	account?: { householdId?: string; ownerUserId?: string },
	userId = ''
): string {
	const params = new URLSearchParams();
	const description = tx.description.trim().slice(0, 191);
	if (description) params.set('contains', description);
	if (account && accountFitsRule(account, tx.householdId ?? '', userId))
		params.set('accountId', tx.accountId);
	if (tx.householdId) params.set('householdId', tx.householdId);
	params.set('sign', String(tx.amount.minor).startsWith('-') ? 'out' : 'in');
	return params.toString();
}

/** What the rule form starts with from a prefill query (unknown or missing values are left empty). */
export function prefillOf(params: Pick<URLSearchParams, 'get'>): {
	contains: string;
	accountId: string;
	/** The line's Household: the rule's owner ("" for a personal rule). */
	householdId: string;
	sign: RuleSign;
} {
	const sign = params.get('sign');
	return {
		contains: (params.get('contains') ?? '').slice(0, 191),
		accountId: params.get('accountId') ?? '',
		householdId: params.get('householdId') ?? '',
		sign: sign === 'in' || sign === 'out' ? sign : 'any'
	};
}
