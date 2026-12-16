import { api } from '#lib/api/client.js';
import { categoryNames } from '#lib/budget/caps.js';
import type { Cashflow } from '#lib/budget/sankey.js';
import { households } from '#lib/ledger/household.svelte.js';
import { request } from '#lib/ledger/request.js';

export type CashflowData = { flow: Cashflow; names: Map<string, string> };

/**
 * The Cashflow of a month with the category names its nodes need: the Household's, or the personal view's (a
 * personal tree also holds lines booked in the categories of the Households the User belongs to). With
 * `subcategories`, every level of the category tree.
 */
export async function loadCashflow(
	month: string,
	householdId?: string,
	subcategories = false
): Promise<{ ok: true; data: CashflowData } | { ok: false; message: string }> {
	const scope = householdId ? { householdId } : {};
	const trees = householdId
		? [{ householdId }]
		: [{}, ...households.list.map((h) => ({ householdId: h.id }))];
	const [res, ...cats] = await Promise.all([
		request(api.GET('/budget/cashflow', { params: { query: { month, subcategories, ...scope } } })),
		...trees.map((query) => request(api.GET('/categories', { params: { query } })))
	]);
	if (!res.ok) return res;
	const names = new Map<string, string>();
	for (const c of cats) if (c.ok) categoryNames(c.data, names);
	return { ok: true, data: { flow: res.data, names } };
}
