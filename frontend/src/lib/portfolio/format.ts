// Pure helpers of the investment screens: ratios, decimals, history ranges and the chart's geometry.
import { i18n } from '#lib/i18n/index.svelte.js';

/** A decimal ratio from the API ("0.4925") as a percentage ("49.25 %"); an empty text when absent. */
export function formatRatio(ratio: string | undefined): string {
	if (ratio === undefined || ratio === '') return '';
	return new Intl.NumberFormat(i18n.tag, {
		style: 'percent',
		minimumFractionDigits: 2,
		maximumFractionDigits: 2
	}).format(Number(ratio));
}

/** Whether a decimal ratio is negative (a loss). */
export const isNegative = (ratio: string | undefined): boolean => Number(ratio ?? '0') < 0;

/**
 * A typed quantity or price as the API's Decimal ("1,5" becomes "1.5" with a comma decimal; "1,000" is refused with a dot one), or null when it is not a positive decimal
 * of at most 12 decimals below 1e15.
 */
export function parseDecimal(input: string, decimal: '.' | ',' = '.'): string | null {
	let text = input.trim();
	// the other separator is grouping, which a quantity or price never has
	if (decimal === ',') {
		if (text.includes('.')) return null;
		text = text.replace(',', '.');
	}
	if (!/^(0|[1-9][0-9]{0,14})(\.[0-9]{1,12})?$/.test(text)) return null;
	return Number(text) > 0 ? text : null;
}

export type OperationKind =
	'buy' | 'sell' | 'dividend' | 'interest' | 'fee' | 'contribution' | 'withdrawal' | 'split';

export const OPERATION_KINDS: OperationKind[] = [
	'buy',
	'sell',
	'dividend',
	'interest',
	'fee',
	'contribution',
	'withdrawal',
	'split'
];

/** The fields each kind of Operation takes (OperationInput): a buy or sale computes its amount server-side. */
export function operationFields(kind: OperationKind): {
	security: boolean;
	quantity: boolean;
	price: boolean;
	amount: boolean;
	fees: boolean;
} {
	const trade = kind === 'buy' || kind === 'sell';
	return {
		security: trade || kind === 'dividend' || kind === 'split',
		quantity: trade || kind === 'split',
		price: trade,
		amount: !trade && kind !== 'split',
		fees: trade
	};
}

export type HistoryInterval = 'day' | 'month';

/** The API's caps on a history: 92 days or 120 month ends, `to` included. */
export const HISTORY_CAP: Record<HistoryInterval, number> = { day: 92, month: 120 };

/** Ranges offered per interval, in steps back from today; each stays within the cap (steps + `to` itself). */
export const HISTORY_RANGES: Record<HistoryInterval, number[]> = {
	day: [30, 60, 90],
	month: [12, 60, 118]
};

const pad = (n: number) => String(n).padStart(2, '0');

/**
 * The `from` date of a history that goes back `steps` days or months from `to` (YYYY-MM-DD). A month history
 * starts on the first day of the month `steps` months back, so that month's end is its first point.
 */
export function historyFrom(to: string, interval: HistoryInterval, steps: number): string {
	const [y, m, d] = to.split('-').map(Number);
	if (interval === 'day') {
		const dt = new Date(Date.UTC(y, m - 1, d - steps));
		return `${dt.getUTCFullYear()}-${pad(dt.getUTCMonth() + 1)}-${pad(dt.getUTCDate())}`;
	}
	const total = y * 12 + (m - 1) - steps;
	return `${Math.floor(total / 12)}-${pad((total % 12) + 1)}-01`;
}

/** Whether a range of `steps` stays inside the API's cap for the interval. */
export const withinCap = (interval: HistoryInterval, steps: number): boolean =>
	steps + 1 <= HISTORY_CAP[interval];

export type ChartPoint = { x: number; y: number };

/**
 * Scales values (oldest first) into a width x height box with a padding; one value is drawn flat in the middle.
 * Values are bigints (minor units), scaled as numbers: a chart does not need exactness.
 */
export function chartPoints(
	values: bigint[],
	width: number,
	height: number,
	pad_ = 8
): ChartPoint[] {
	if (values.length === 0) return [];
	const nums = values.map(Number);
	const min = Math.min(...nums);
	const max = Math.max(...nums);
	const span = max - min;
	const w = Math.max(0, width - 2 * pad_);
	const h = Math.max(0, height - 2 * pad_);
	return nums.map((v, i) => ({
		x: pad_ + (nums.length === 1 ? w / 2 : (i / (nums.length - 1)) * w),
		y: pad_ + (span === 0 ? h / 2 : h - ((v - min) / span) * h)
	}));
}

/** An SVG path through the points ("" when none). */
export function linePath(points: ChartPoint[]): string {
	return points
		.map((p, i) => `${i === 0 ? 'M' : 'L'}${p.x.toFixed(1)} ${p.y.toFixed(1)}`)
		.join(' ');
}

/** An API decimal ("1.5") written with the language's separator, by swapping the character (never via Number). */
export const localeDecimal = (value: string | undefined, decimal: '.' | ','): string =>
	decimal === ',' ? (value ?? '').replace('.', ',') : (value ?? '');

/** Whether a 409's message is the "sale exceeds what is held" one (other conflicts are not about quantities). */
export const isOversell = (detail: string | undefined): boolean =>
	!!detail && detail.includes('exceed the quantity held');

/** How much of a Contribution room limit is used, 0 to 100 (clamped); 0 without a limit, 100 for a zero limit with use. */
export function roomPercent(used: bigint, limit: bigint | null): number {
	if (limit === null) return 0;
	if (limit <= 0n) return used > 0n ? 100 : 0;
	const u = used < 0n ? 0n : used;
	const p = Number((u * 100n) / limit);
	return Math.min(100, p);
}
