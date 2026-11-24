// Pure helpers of a Holding's price chart: the ranges, and the period return computed from Prices (ADR 0019).

export type RangeKey = '1m' | '3m' | '6m' | '1y' | '5y' | 'all';

export const RANGES: RangeKey[] = ['1m', '3m', '6m', '1y', '5y', 'all'];

/** The months each range reaches back; "all" has none (the whole stored history). */
const MONTHS: Record<Exclude<RangeKey, 'all'>, number> = {
	'1m': 1,
	'3m': 3,
	'6m': 6,
	'1y': 12,
	'5y': 60
};

export type PricePoint = { date: string; price: string };

/** The first date of a range ending on `today` (YYYY-MM-DD), "" for "all". A day past the target month's end is clamped. */
export function rangeStart(today: string, key: RangeKey): string {
	if (key === 'all') return '';
	const [y, m, d] = today.split('-').map(Number);
	const total = y * 12 + (m - 1) - MONTHS[key];
	const year = Math.floor(total / 12);
	const month = total % 12;
	const last = new Date(Date.UTC(year, month + 1, 0)).getUTCDate();
	const pad = (n: number) => String(n).padStart(2, '0');
	return `${year}-${pad(month + 1)}-${pad(Math.min(d, last))}`;
}

/** The Prices (oldest first) dated within the range. */
export function inRange<T extends { date: string }>(
	prices: T[],
	today: string,
	key: RangeKey
): T[] {
	const from = rangeStart(today, key);
	return from === '' ? prices : prices.filter((p) => p.date >= from);
}

/**
 * The Price move over the points as a ratio of the first Price (0.05 is +5 %): the "period return". Not
 * time-weighted: it ignores quantity changes and dividends. Null with fewer than two points or a first Price of zero.
 */
export function periodReturn(points: PricePoint[]): number | null {
	if (points.length < 2) return null;
	const first = Number(points[0].price);
	const last = Number(points[points.length - 1].price);
	if (!(first > 0) || !Number.isFinite(last)) return null;
	return (last - first) / first;
}
