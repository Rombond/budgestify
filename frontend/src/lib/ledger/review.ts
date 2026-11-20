// The "À catégoriser" review screen: pure helpers over the Merchant groups of GET /categorisation/suggestions.
import type { components } from '#lib/api/schema.js';

export type SuggestionGroup = components['schemas']['CategorySuggestionGroup'];
export type CategorySuggestion = components['schemas']['CategorySuggestion'];
export type CategorisationRun = components['schemas']['CategorisationRun'];
export type RunGroup = components['schemas']['CategorisationRunGroup'];

/** "Accept all" takes the groups whose best suggestion reaches this confidence (percent). */
export const ACCEPT_THRESHOLD = 80;

/** The most lines one `lines` run takes (the API refuses more). */
export const MAX_RUN_LINES = 500;

/** What identifies a group on the screen: its category set, its Merchant and its sign. */
export function groupKey(g: Pick<SuggestionGroup, 'householdId' | 'merchantKey' | 'sign'>): string {
	return `${g.householdId ?? ''}|${g.merchantKey}|${g.sign}`;
}

/** Whether "Accept all" would take the group: a suggestion at or above the threshold, never a possible Transfer. */
export function isConfident(g: SuggestionGroup, threshold = ACCEPT_THRESHOLD): boolean {
	return !g.possibleTransfer && !!g.suggestion && g.suggestion.confidence >= threshold;
}

/** The groups to review, and those that look like moves between the User's own Accounts (shown apart). */
export function splitGroups(groups: SuggestionGroup[]): {
	review: SuggestionGroup[];
	transfers: SuggestionGroup[];
} {
	return {
		review: groups.filter((g) => !g.possibleTransfer),
		transfers: groups.filter((g) => g.possibleTransfer)
	};
}

/** A group "Accept all" would categorise, with the category it would get. */
export type Acceptance = { group: SuggestionGroup; categoryId: string };

/** The most groups one `groups` run takes (the API refuses more). */
export const MAX_RUN_GROUPS = 100;

/**
 * What "Accept all" takes: the groups not skipped whose best suggestion reaches the threshold (never a possible
 * Transfer), each with the category the User picked, else the suggested one. The confirmation count and the runs
 * both come from this one list, so they always agree.
 */
export function acceptAllGroups(
	groups: SuggestionGroup[],
	picks: Record<string, string>,
	skipped: ReadonlySet<string>,
	threshold = ACCEPT_THRESHOLD
): Acceptance[] {
	return groups
		.filter((g) => !skipped.has(groupKey(g)) && isConfident(g, threshold))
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
 * The ids to send in a `lines` run when the User unticked some lines of an expanded group; null when every
 * line stays ticked (the whole group is then sent as a `groups` run, which also takes lines not shown).
 */
export function tickedIds(all: string[], unticked: Set<string>): string[] | null {
	const ticked = all.filter((id) => !unticked.has(id));
	return ticked.length === all.length ? null : ticked;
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
