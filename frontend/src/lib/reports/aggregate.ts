// Pure helpers of the reports screen: sums of the monthly figures over the range.
import { minorOf, type Money } from '#lib/ledger/money.js';
import { shiftMonth, validMonth } from '#lib/budget/month.js';

/** The API's cap on a report range, in months. */
export const MAX_RANGE = 60;

/** The months between two YYYY-MM (inclusive), or 0 when the range is invalid. */
export function rangeLength(from: string, to: string): number {
	if (!validMonth(from) || !validMonth(to)) return 0;
	const [fy, fm] = from.split('-').map(Number);
	const [ty, tm] = to.split('-').map(Number);
	const n = (ty - fy) * 12 + (tm - fm) + 1;
	return n >= 1 ? n : 0;
}

/** Whether the range is one the API accepts: from <= to, at most MAX_RANGE months. */
export const validRange = (from: string, to: string): boolean => {
	const n = rangeLength(from, to);
	return n >= 1 && n <= MAX_RANGE;
};

/** The default range: the last `count` months up to `month`. */
export const lastMonths = (month: string, count: number) => ({
	from: shiftMonth(month, -(count - 1)),
	to: month
});

/** Sum of amounts in minor units. */
export function sumMinor(amounts: Money[]): bigint {
	return amounts.reduce((acc, m) => acc + minorOf(m), 0n);
}

const KEY_NONE = '';

/** Spending by category summed over the months: own amount and subtree total, expenses and income apart. */
export function sumSpending(
	months: {
		categories: { categoryId?: string; kind: 'expense' | 'income'; own: Money; total: Money }[];
	}[]
): { categoryId?: string; kind: 'expense' | 'income'; own: bigint; total: bigint }[] {
	const rows = new Map<
		string,
		{ categoryId?: string; kind: 'expense' | 'income'; own: bigint; total: bigint }
	>();
	for (const m of months) {
		for (const c of m.categories) {
			const key = `${c.kind}:${c.categoryId ?? KEY_NONE}`;
			const row = rows.get(key) ?? { categoryId: c.categoryId, kind: c.kind, own: 0n, total: 0n };
			row.own += minorOf(c.own);
			row.total += minorOf(c.total);
			rows.set(key, row);
		}
	}
	return [...rows.values()].sort(
		(a, b) => Number(b.kind === 'expense') - Number(a.kind === 'expense') || cmp(b.total, a.total)
	);
}

/** Planned against actual by category summed over the months (the subtree figures). */
export function sumPlan(
	months: {
		rows: { categoryId?: string; kind: 'expense' | 'income'; planned: Money; actual: Money }[];
	}[]
): { categoryId?: string; kind: 'expense' | 'income'; planned: bigint; actual: bigint }[] {
	const rows = new Map<
		string,
		{ categoryId?: string; kind: 'expense' | 'income'; planned: bigint; actual: bigint }
	>();
	for (const m of months) {
		for (const r of m.rows) {
			const key = `${r.kind}:${r.categoryId ?? KEY_NONE}`;
			const row = rows.get(key) ?? {
				categoryId: r.categoryId,
				kind: r.kind,
				planned: 0n,
				actual: 0n
			};
			row.planned += minorOf(r.planned);
			row.actual += minorOf(r.actual);
			rows.set(key, row);
		}
	}
	return [...rows.values()].sort(
		(a, b) =>
			Number(b.kind === 'expense') - Number(a.kind === 'expense') || cmp(b.planned, a.planned)
	);
}

/** Each Member's total savings summed over the months, in the order of first appearance. */
export function sumMemberSavings(
	months: { members: { memberId: string; name: string; total: { savings: Money } }[] }[]
): { memberId: string; name: string; savings: bigint }[] {
	const out = new Map<string, { memberId: string; name: string; savings: bigint }>();
	for (const m of months) {
		for (const mem of m.members) {
			const row = out.get(mem.memberId) ?? { memberId: mem.memberId, name: mem.name, savings: 0n };
			row.savings += minorOf(mem.total.savings);
			out.set(mem.memberId, row);
		}
	}
	return [...out.values()];
}

function cmp(a: bigint, b: bigint): number {
	return a > b ? 1 : a < b ? -1 : 0;
}
