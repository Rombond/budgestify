// The Caps screen's tree: the category tree of a Household (or the personal one) with each category's Cap and
// the month's status, and the helpers that turn the report into what is drawn.
import type { components } from '#lib/api/schema.js';
import { categoryLabel, type Labelled } from '#lib/ledger/categories.js';
import { minorOf } from '#lib/ledger/money.js';

export type Category = components['schemas']['Category'];
export type CapReport = components['schemas']['CapReport'];
export type CapStatus = components['schemas']['CapStatus'];
export type Cap = components['schemas']['Cap'];

export type CapNode = {
	id: string;
	/** What the label comes from: see categoryLabel (the label follows the UI language). */
	cat: Labelled;
	depth: number;
	/** Income categories take no Cap. */
	cappable: boolean;
	cap?: Cap;
	status?: CapStatus;
	children: CapNode[];
};

/**
 * The category tree with the report's Caps and statuses attached. Income subtrees are left out (they never
 * count as spending and take no Cap).
 */
export function buildCapTree(
	tree: Category[],
	report: Pick<CapReport, 'caps' | 'statuses'>
): CapNode[] {
	const caps = new Map(report.caps.map((c) => [c.categoryId, c]));
	const statuses = new Map(report.statuses.map((s) => [s.categoryId, s]));
	const walk = (cats: Category[], depth: number): CapNode[] =>
		cats
			.filter((c) => c.kind !== 'income')
			.map((c) => ({
				id: c.id,
				cat: c,
				depth,
				cappable: true,
				cap: caps.get(c.id),
				status: statuses.get(c.id),
				children: walk(c.children, depth + 1)
			}));
	return walk(tree, 0);
}

/** The tree in display order (parents before their children). */
export function flattenCapTree(nodes: CapNode[]): CapNode[] {
	return nodes.flatMap((n) => [n, ...flattenCapTree(n.children)]);
}

/** Category labels by id, from a tree (seeded ones in the current UI language). */
export function categoryNames(
	tree: Category[],
	out = new Map<string, string>()
): Map<string, string> {
	for (const c of tree) {
		out.set(c.id, categoryLabel(c));
		categoryNames(c.children, out);
	}
	return out;
}

/**
 * How much of a Cap is spent, as a whole percentage for a progress bar: 0 to 100 (clamped), with `over` when the
 * spending passes the Cap. A zero Cap is full (100) as soon as anything is spent.
 */
export function capProgress(spent: bigint, cap: bigint): { percent: number; over: boolean } {
	const s = spent < 0n ? 0n : spent;
	if (cap <= 0n) return { percent: s > 0n ? 100 : 0, over: s > 0n };
	const over = s > cap;
	const percent = over ? 100 : Number((s * 100n) / cap);
	return { percent, over };
}

/** capProgress for an API status. */
export function statusProgress(status: CapStatus): { percent: number; over: boolean } {
	const p = capProgress(minorOf(status.spent), minorOf(status.cap));
	return { percent: p.percent, over: status.over || p.over };
}

/**
 * The currency most of these Accounts use (the first one met on a tie), for a personal tree with no Cap yet; null
 * without Accounts.
 */
export function mostCommonCurrency(accounts: { currency: string }[]): string | null {
	const counts = new Map<string, number>();
	let best: string | null = null;
	for (const a of accounts) {
		const n = (counts.get(a.currency) ?? 0) + 1;
		counts.set(a.currency, n);
		if (best === null || n > (counts.get(best) ?? 0)) best = a.currency;
	}
	return best;
}
