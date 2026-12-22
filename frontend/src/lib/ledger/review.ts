// The "À catégoriser" review screen: pure helpers over the Merchant groups of GET /categorisation/suggestions.
import type { components } from '#lib/api/schema.js';

export type SuggestionGroup = components['schemas']['CategorySuggestionGroup'];
export type CategorySuggestion = components['schemas']['CategorySuggestion'];
export type CategorisationRun = components['schemas']['CategorisationRun'];
export type RunGroup = components['schemas']['CategorisationRunGroup'];

/** The confidence levels (percent) the "Select all" helper offers, and the one it starts on. */
export const SELECT_THRESHOLDS = [60, 70, 80, 90] as const;
export const DEFAULT_SELECT_THRESHOLD = 80;

/** The most lines one `lines` run takes (the API refuses more). */
export const MAX_RUN_LINES = 500;

/** What identifies a group on the screen: its category set, its Merchant and its sign. */
export function groupKey(g: Pick<SuggestionGroup, 'householdId' | 'merchantKey' | 'sign'>): string {
	return `${g.householdId ?? ''}|${g.merchantKey}|${g.sign}`;
}

/** Whether the "Select all" helper picks the group: a suggestion at or above the threshold, never a possible Transfer. */
export function isConfident(g: SuggestionGroup, threshold = DEFAULT_SELECT_THRESHOLD): boolean {
	return !g.possibleTransfer && !!g.suggestion && g.suggestion.confidence >= threshold;
}

/** The groups to review, those that look like moves between the User's own Accounts, and those ignored (shown apart). */
export function splitGroups(groups: SuggestionGroup[]): {
	review: SuggestionGroup[];
	transfers: SuggestionGroup[];
	ignored: SuggestionGroup[];
} {
	return {
		review: groups.filter((g) => !g.ignored && !g.possibleTransfer),
		transfers: groups.filter((g) => !g.ignored && g.possibleTransfer),
		ignored: groups.filter((g) => g.ignored)
	};
}

/** A group an acceptance would categorise, with the category it would get. */
export type Acceptance = { group: SuggestionGroup; categoryId: string };

/** The most groups one `groups` run takes (the API refuses more). */
export const MAX_RUN_GROUPS = 100;

/** The groups to list: biggest first (most lines), ties by Merchant label so the order is stable. */
export function sortByCount(groups: SuggestionGroup[]): SuggestionGroup[] {
	return [...groups].sort((a, b) => b.count - a.count || a.merchant.localeCompare(b.merchant));
}

/** The keys of the groups the "Select all ≥ X%" helper picks. */
export function keysAtLeast(groups: SuggestionGroup[], threshold: number): string[] {
	return groups.filter((g) => isConfident(g, threshold)).map(groupKey);
}

/**
 * What "Accept selection" takes: the selected groups, at any confidence, each with the category the User picked,
 * else the suggested one; a group with no category is left out. The count and the runs come from this one list.
 */
export function acceptSelection(
	groups: SuggestionGroup[],
	picks: Record<string, string>,
	selected: ReadonlySet<string>
): Acceptance[] {
	return groups
		.filter((g) => selected.has(groupKey(g)))
		.map((group) => ({ group, categoryId: chosenCategory(group, picks) }))
		.filter((a) => a.categoryId !== '');
}

/** How many groups and lines an acceptance list covers. */
export function acceptCount(list: Acceptance[]): { groups: number; lines: number } {
	return { groups: list.length, lines: list.reduce((n, a) => n + a.group.count, 0) };
}

/** The list cut into pieces of at most `size` (one request each). */
export function chunk<T>(items: T[], size: number): T[][] {
	const out: T[][] = [];
	for (let i = 0; i < items.length; i += size) out.push(items.slice(i, i + size));
	return out;
}

/** The category a group would get: the one the User picked, else the best suggestion's, else none (""). */
export function chosenCategory(g: SuggestionGroup, picks: Record<string, string>): string {
	const key = groupKey(g);
	// a pick that was set and emptied means "no category", not "back to the suggestion"
	return key in picks ? picks[key] : (g.suggestion?.categoryId ?? '');
}

/** The body entry of a `groups` run for one group; `always` also asks for the rule "this Merchant goes there". */
export function runGroup(g: SuggestionGroup, categoryId: string, always = false): RunGroup {
	return always
		? { merchantKey: g.merchantKey, sign: g.sign, categoryId, createRule: true }
		: { merchantKey: g.merchantKey, sign: g.sign, categoryId };
}

/** The rule "always" stands for, for a group accepted line by line (a `lines` run cannot create one). */
export function groupRule(
	g: Pick<SuggestionGroup, 'householdId' | 'merchantKey' | 'merchant' | 'sign'>,
	categoryId: string
): components['schemas']['CategorisationRuleInput'] {
	return {
		name: g.merchant,
		merchantKey: g.merchantKey,
		sign: g.sign,
		categoryId,
		...(g.householdId ? { householdId: g.householdId } : {})
	};
}

/**
 * How many of the listed uncategorised lines of a Merchant are "similar" to a line just categorised: same sign,
 * same category set (Household or personal), the line itself left out.
 */
export function similarLines<
	T extends { id: string; householdId?: string; amount: { minor: string | number } }
>(lines: T[], line: { id: string; householdId?: string; amount: { minor: string | number } }): T[] {
	const negative = (a: { minor: string | number }) => BigInt(a.minor) < 0n;
	return lines.filter(
		(l) =>
			l.id !== line.id &&
			(l.householdId ?? '') === (line.householdId ?? '') &&
			negative(l.amount) === negative(line.amount)
	);
}

/** The sign of a line's amount as the API names it: "out" for spending, "in" for income. */
export function signOf(amount: { minor: string | number }): 'in' | 'out' {
	return BigInt(amount.minor) < 0n ? 'out' : 'in';
}
