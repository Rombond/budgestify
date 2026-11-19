// Small loaders shared by the ledger screens.
import { api } from '#lib/api/client.js';
import type { components } from '#lib/api/schema.js';
import { flattenCategories, type CategoryOption } from './categories.js';
import { request, type Result } from './request.js';

export type Account = components['schemas']['Account'];
export type Transaction = components['schemas']['Transaction'];
export type Member = components['schemas']['Member'];
export type AuditEntry = components['schemas']['AuditEntry'];

/** The category picker options of a Household, or the personal ones without householdId. */
export async function loadCategories(householdId?: string): Promise<Result<CategoryOption[]>> {
	const res = await request(
		api.GET('/categories', { params: { query: householdId ? { householdId } : {} } })
	);
	return res.ok ? { ok: true, data: flattenCategories(res.data) } : res;
}

/** One category tree for a picker: the personal one, or a Household's. */
export type CategoryGroup = { householdId?: string; label: string; options: CategoryOption[] };

/**
 * Several category trees at once (a list may hold lines of the personal tree and of several Households). A tree
 * that fails to load is left out.
 */
export async function loadCategoryGroups(
	trees: { householdId?: string; label: string }[]
): Promise<CategoryGroup[]> {
	const results = await Promise.all(trees.map((tr) => loadCategories(tr.householdId)));
	return trees.flatMap((tr, i) => {
		const res = results[i];
		return res.ok ? [{ ...tr, options: res.data }] : [];
	});
}

export function loadAccounts(): Promise<Result<Account[]>> {
	return request(api.GET('/accounts'));
}

export function loadMembers(householdId: string): Promise<Result<Member[]>> {
	return request(
		api.GET('/households/{householdId}/members', { params: { path: { householdId } } })
	);
}

/** Today in the browser's time zone, as YYYY-MM-DD. */
export function today(): string {
	const d = new Date();
	const pad = (n: number) => String(n).padStart(2, '0');
	return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** Classes of a native <select>, matching the Input component. */
export const SELECT_CLASS =
	'h-9 w-full min-w-0 rounded-md border border-input bg-transparent px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50 dark:bg-input/30';
