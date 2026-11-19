// The what-if comparison of a Scenario: which baseline a month gets, the numbers entered by hand and how the
// result is read (grouped by currency, who gains and who loses).
import type { components } from '#lib/api/schema.js';
import { amountText, knownCurrency, minorOf, parseAmount, toMoney } from '#lib/ledger/money.js';
import { monthOf } from './month.js';
import type { ScenarioLineKind } from './scenario.js';

export type Comparison = components['schemas']['ScenarioComparison'];
export type ComparisonRow = components['schemas']['ComparisonRow'];
export type ComparisonTotals = components['schemas']['ComparisonTotals'];
export type ComparisonInput = components['schemas']['ScenarioComparisonInput'];
export type BaselineEntry = components['schemas']['BaselineEntry'];

export type BaselineMode = 'medians' | 'manual';

/** The API's limits (ledger.DefaultMedianMonths, MaxMedianMonths, MaxLineMinor). */
export const DEFAULT_MEDIAN_MONTHS = 6;
export const MAX_MEDIAN_MONTHS = 24;
export const MAX_ENTRY_MINOR = 10_000_000_000_000n;

/** A month after the current one: its baseline is medians or entered numbers, not actuals. */
export function isFutureMonth(month: string, now: Date = new Date()): boolean {
	return month > monthOf(now);
}

/** Numbers entered by hand, by `${kind}:${categoryId}` ('' is uncategorised); a blank text means zero. */
export type ManualDraft = Record<string, string>;

export const manualKey = (kind: ScenarioLineKind, categoryId: string) => `${kind}:${categoryId}`;

export type ManualError = { key: string };

/**
 * The entries of a manual baseline in `currency`. Blank texts are left out; the first text that is not a
 * non-negative amount is the error.
 */
export function manualEntries(
	draft: ManualDraft,
	currency: string,
	decimal: '.' | ',' = '.'
): { ok: true; entries: BaselineEntry[] } | { ok: false; error: ManualError } {
	if (!knownCurrency(currency)) return { ok: false, error: { key: '' } };
	const entries: BaselineEntry[] = [];
	for (const [key, text] of Object.entries(draft)) {
		if (text.trim() === '') continue;
		const minor = parseAmount(text, currency, decimal);
		if (minor === null || minor < 0n || minor > MAX_ENTRY_MINOR)
			return { ok: false, error: { key } };
		const sep = key.indexOf(':');
		const categoryId = key.slice(sep + 1);
		entries.push({
			kind: key.slice(0, sep) as ScenarioLineKind,
			...(categoryId ? { categoryId } : {}),
			amount: toMoney(minor, currency)
		});
	}
	return { ok: true, entries };
}

/** A manual draft started from a result's baseline (the medians), in `currency`. */
export function seedManual(
	rows: ComparisonRow[],
	currency: string,
	decimal: '.' | ',' = '.'
): ManualDraft {
	const out: ManualDraft = {};
	for (const r of rows) {
		if (r.baseline.currency !== currency) continue;
		out[manualKey(r.kind, r.categoryId ?? '')] = amountText(minorOf(r.baseline), currency, decimal);
	}
	return out;
}

/** A whole number of months from 1 to 24, or null. */
export function medianMonths(text: string): number | null {
	if (!/^\d+$/.test(text.trim())) return null;
	const n = Number(text.trim());
	return n >= 1 && n <= MAX_MEDIAN_MONTHS ? n : null;
}

/** The comparison body: the baseline only matters (and is sent) for a future month. */
export function comparisonBody(
	month: string,
	baseline: { mode: BaselineMode; months: number; entries: BaselineEntry[] },
	now: Date = new Date()
): ComparisonInput {
	if (!isFutureMonth(month, now)) return { month };
	return {
		month,
		baseline:
			baseline.mode === 'manual'
				? { mode: 'manual', entries: baseline.entries }
				: { mode: 'medians', months: baseline.months }
	};
}

export type CurrencyRows = {
	currency: string;
	income: ComparisonRow[];
	spending: ComparisonRow[];
	totals: ComparisonTotals | undefined;
};

/** The rows of a comparison split by currency, income then spending (the API already orders them). */
export function byCurrency(c: Comparison): CurrencyRows[] {
	const codes = [
		...new Set([...c.rows.map((r) => r.baseline.currency), ...c.totals.map((x) => x.currency)])
	].sort();
	return codes.map((currency) => ({
		currency,
		income: c.rows.filter((r) => r.baseline.currency === currency && r.kind === 'income'),
		spending: c.rows.filter((r) => r.baseline.currency === currency && r.kind === 'charge'),
		totals: c.totals.find((x) => x.currency === currency)
	}));
}

/** Whether a change is good news: more income, less spending, more left over. */
export function tone(kind: ScenarioLineKind | 'leftOver', delta: bigint): 'good' | 'bad' | 'none' {
	if (delta === 0n) return 'none';
	const up = delta > 0n;
	return (kind === 'charge' ? !up : up) ? 'good' : 'bad';
}
