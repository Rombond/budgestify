// Pure helpers of the home dashboard: which Caps are at risk this month, and which Due items come next.
import { statusProgress, type CapStatus } from '#lib/budget/caps.js';
import { minorOf } from '#lib/ledger/money.js';
import { addDays, OVERDUE_LOOKBACK_DAYS, type DueItem } from '#lib/ledger/recurring.js';

/** Share of a Cap (in percent) from which it is shown as at risk. */
export const AT_RISK_PERCENT = 80;
/** How many lines each list of the dashboard shows. */
export const HOME_LIMIT = 5;
/** How far ahead the Upcoming card looks, in days. */
export const UPCOMING_DAYS = 30;

export type CapAtRisk = { status: CapStatus; percent: number; over: boolean };

/** spent / cap in basis points, only to order Caps past 100 % (a zero Cap with spending comes first). */
function usage(status: CapStatus): bigint {
	const spent = minorOf(status.spent) < 0n ? 0n : minorOf(status.spent);
	const cap = minorOf(status.cap);
	if (cap <= 0n) return spent > 0n ? BigInt(Number.MAX_SAFE_INTEGER) : 0n;
	return (spent * 10000n) / cap;
}

/**
 * The Caps over or at least `threshold` percent used (statusProgress), over ones first, then the most used, at
 * most `limit`.
 */
export function capsAtRisk(
	statuses: CapStatus[],
	threshold = AT_RISK_PERCENT,
	limit = HOME_LIMIT
): CapAtRisk[] {
	return statuses
		.map((status) => ({ status, ...statusProgress(status), use: usage(status) }))
		.filter((c) => c.over || c.percent >= threshold)
		.sort((a, b) => Number(b.over) - Number(a.over) || (b.use > a.use ? 1 : b.use < a.use ? -1 : 0))
		.slice(0, limit)
		.map(({ status, percent, over }) => ({ status, percent, over }));
}

/** The window of the Upcoming list: today to `UPCOMING_DAYS` ahead. */
export function upcomingWindow(today: string): { from: string; to: string } {
	return { from: today, to: addDays(today, UPCOMING_DAYS) };
}

/** The window where overdue Due items are looked for: the year before today. */
export function overdueLookback(today: string): { from: string; to: string } {
	return { from: addDays(today, -OVERDUE_LOOKBACK_DAYS), to: addDays(today, -1) };
}

const byDate = (a: DueItem, b: DueItem) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0);
const key = (it: DueItem) => `${it.chargeId}/${it.date}`;

/**
 * The Due items to show: the overdue ones first, then those still to settle (due in their grace period, or
 * upcoming), each by date, at most `limit` in all; and how many are overdue (null when the lookback failed to
 * load, so no count is shown). `past` is the lookback window's list, `next` the upcoming window's.
 */
export function nextDueItems(
	next: DueItem[],
	past: DueItem[] | null,
	limit = HOME_LIMIT
): { items: DueItem[]; overdue: number | null } {
	const seen = new Set<string>();
	const all = [...(past ?? []), ...next].filter((it) => {
		if (seen.has(key(it))) return false;
		seen.add(key(it));
		return true;
	});
	const overdue = all.filter((it) => it.state === 'overdue').sort(byDate);
	const open = all.filter((it) => it.state === 'due' || it.state === 'upcoming').sort(byDate);
	return {
		items: [...overdue, ...open].slice(0, limit),
		overdue: past === null ? null : overdue.length
	};
}
