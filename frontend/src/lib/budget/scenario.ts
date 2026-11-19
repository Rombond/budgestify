// A Scenario being edited (strings as typed) and its round trip to the API's ScenarioInput.
import type { components } from '#lib/api/schema.js';
import { amountText, minorOf, parseAmount, toMoney, knownCurrency } from '#lib/ledger/money.js';

/** The API's limits on a Scenario (ScenarioInput; MaxLineMinor in the backend). */
export const MAX_LINES = 200;
export const MAX_CATEGORIES = 200;
export const MAX_LINE_MINOR = 10_000_000_000_000n;

export type Scenario = components['schemas']['Scenario'];
export type ScenarioInput = components['schemas']['ScenarioInput'];
export type ScenarioLineKind = components['schemas']['ScenarioLineKind'];
export type Schedule = components['schemas']['Schedule'];
export type ForecastTotals = components['schemas']['ForecastTotals'];
export type RecurringCharge = components['schemas']['RecurringCharge'];

export type ScheduleUnit = Schedule['unit'];
export type DayMode = NonNullable<Schedule['dayMode']>;

export type LineDraft = {
	/** Stable key for the editor list. */
	key: string;
	/** The charge this line replaces, or '' for a new line. */
	chargeId: string;
	name: string;
	kind: ScenarioLineKind;
	amount: string;
	currency: string;
	every: string;
	unit: ScheduleUnit;
	dayMode: DayMode;
	start: string;
	/** 'none', 'end' (a last date) or 'count' (a number of occurrences). */
	ends: 'none' | 'end' | 'count';
	end: string;
	count: string;
};

/** A category override as typed: what the category amounts to in the Scenario. */
export type CategoryDraft = { key: string; categoryId: string; amount: string; currency: string };

export type ScenarioDraft = {
	name: string;
	removeChargeIds: string[];
	lines: LineDraft[];
	categories: CategoryDraft[];
};

export type DraftError =
	| { field: 'name' }
	| { field: 'tooManyLines' | 'tooManyCategories' }
	| { field: 'goneLine'; line: number }
	| {
			field: 'amount' | 'currency' | 'every' | 'start' | 'end' | 'count' | 'lineName';
			line: number;
	  }
	| { field: 'duplicate'; line: number }
	| { field: 'catCategory' | 'catAmount' | 'catCurrency' | 'catDuplicate'; line: number };

let keys = 0;
function nextKey(): string {
	keys += 1;
	return `line-${keys}`;
}

/** An empty line starting on `start`, in `currency`. */
export function emptyLine(currency: string, start: string): LineDraft {
	return {
		key: nextKey(),
		chargeId: '',
		name: '',
		kind: 'charge',
		amount: '',
		currency,
		every: '1',
		unit: 'month',
		dayMode: 'fixed',
		start,
		ends: 'none',
		end: '',
		count: ''
	};
}

/** An empty category override in `currency`. */
export function emptyCategory(currency: string): CategoryDraft {
	return { key: nextKey(), categoryId: '', amount: '', currency };
}

function scheduleDraft(s: Schedule) {
	return {
		every: String(s.every),
		unit: s.unit,
		dayMode: s.dayMode ?? 'fixed',
		start: s.start,
		ends: (s.end ? 'end' : s.count ? 'count' : 'none') as LineDraft['ends'],
		end: s.end ?? '',
		count: s.count ? String(s.count) : ''
	};
}

/**
 * A line replacing a Recurring charge, filled from it (its sign gives the kind). decimal: the language's decimal
 * separator, so the amount reads back with parseAmount.
 */
export function lineFromCharge(c: RecurringCharge, decimal: '.' | ',' = '.'): LineDraft {
	const minor = minorOf(c.amount);
	return {
		key: nextKey(),
		chargeId: c.id,
		name: c.name,
		kind: minor > 0n ? 'income' : 'charge',
		amount: amountText(minor < 0n ? -minor : minor, c.amount.currency, decimal),
		currency: c.amount.currency,
		...scheduleDraft(c.schedule)
	};
}

/** The editor's draft of a saved Scenario. */
export function draftFromScenario(s: Scenario, decimal: '.' | ',' = '.'): ScenarioDraft {
	return {
		name: s.name,
		removeChargeIds: [...s.removeChargeIds],
		lines: s.lines.map((l) => ({
			key: nextKey(),
			chargeId: l.chargeId ?? '',
			name: l.name,
			kind: l.kind,
			amount: amountText(minorOf(l.amount), l.amount.currency, decimal),
			currency: l.amount.currency,
			...scheduleDraft(l.schedule)
		})),
		categories: s.categories.map((c) => ({
			key: nextKey(),
			categoryId: c.categoryId,
			amount: amountText(minorOf(c.amount), c.amount.currency, decimal),
			currency: c.amount.currency
		}))
	};
}

const DATE = /^(19[0-9]{2}|2[01][0-9]{2}|2200)-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])$/;

function positiveInt(text: string, max: number): number | null {
	if (!/^\d+$/.test(text.trim())) return null;
	const n = Number(text.trim());
	return n >= 1 && n <= max ? n : null;
}

/** The charge ids of a draft that are not among `known` (deleted, archived or moved since it was saved). */
export function goneCharges(
	draft: ScenarioDraft,
	known: Set<string>
): { removals: string[]; lines: number[] } {
	return {
		removals: draft.removeChargeIds.filter((id) => !known.has(id)),
		lines: draft.lines.flatMap((l, i) => (l.chargeId && !known.has(l.chargeId) ? [i] : []))
	};
}

/**
 * The API body of a draft, or the first invalid field. Amounts are positive (the kind gives the direction); a
 * charge may appear once across removals and replacements. `householdId` is sent on create only. With `known`
 * (the charges still in the plan), removals of gone charges are dropped and a line replacing one is an error.
 */
export function draftToInput(
	draft: ScenarioDraft,
	options: { householdId?: string; decimal?: '.' | ','; known?: Set<string> } = {}
): { ok: true; body: ScenarioInput } | { ok: false; error: DraftError } {
	const name = draft.name.trim();
	if (!name || name.length > 100) return { ok: false, error: { field: 'name' } };
	if (draft.lines.length > MAX_LINES) return { ok: false, error: { field: 'tooManyLines' } };
	const known = options.known;
	const removeChargeIds = known
		? draft.removeChargeIds.filter((id) => known.has(id))
		: [...draft.removeChargeIds];
	const seen = new Set(removeChargeIds);
	const lines: NonNullable<ScenarioInput['lines']> = [];
	for (const [i, l] of draft.lines.entries()) {
		const lineName = l.name.trim();
		if (!lineName || lineName.length > 191)
			return { ok: false, error: { field: 'lineName', line: i } };
		const currency = l.currency.trim().toUpperCase();
		if (!knownCurrency(currency)) return { ok: false, error: { field: 'currency', line: i } };
		const minor = parseAmount(l.amount, currency, options.decimal);
		if (minor === null || minor <= 0n || minor > MAX_LINE_MINOR)
			return { ok: false, error: { field: 'amount', line: i } };
		const every = positiveInt(l.every, 1000);
		if (every === null) return { ok: false, error: { field: 'every', line: i } };
		if (!DATE.test(l.start)) return { ok: false, error: { field: 'start', line: i } };
		// dayMode only matters for months and years; the API reads it as fixed otherwise
		const monthly = l.unit === 'month' || l.unit === 'year';
		const schedule: Schedule = {
			every,
			unit: l.unit,
			dayMode: monthly ? l.dayMode : 'fixed',
			start: l.start
		};
		if (l.ends === 'end') {
			if (!DATE.test(l.end) || l.end < l.start)
				return { ok: false, error: { field: 'end', line: i } };
			schedule.end = l.end;
		} else if (l.ends === 'count') {
			const count = positiveInt(l.count, 100000);
			if (count === null) return { ok: false, error: { field: 'count', line: i } };
			schedule.count = count;
		}
		if (l.chargeId && known && !known.has(l.chargeId))
			return { ok: false, error: { field: 'goneLine', line: i } };
		if (l.chargeId) {
			if (seen.has(l.chargeId)) return { ok: false, error: { field: 'duplicate', line: i } };
			seen.add(l.chargeId);
		}
		lines.push({
			...(l.chargeId ? { chargeId: l.chargeId } : {}),
			name: lineName,
			kind: l.kind,
			amount: toMoney(minor, currency),
			schedule
		});
	}
	if (draft.categories.length > MAX_CATEGORIES)
		return { ok: false, error: { field: 'tooManyLines' } };
	const categories: NonNullable<ScenarioInput['categories']> = [];
	const overridden = new Set<string>();
	for (const [i, c] of draft.categories.entries()) {
		if (!c.categoryId) return { ok: false, error: { field: 'catCategory', line: i } };
		const currency = c.currency.trim().toUpperCase();
		if (!knownCurrency(currency)) return { ok: false, error: { field: 'catCurrency', line: i } };
		const minor = parseAmount(c.amount, currency, options.decimal);
		if (minor === null || minor < 0n || minor > MAX_LINE_MINOR)
			return { ok: false, error: { field: 'catAmount', line: i } };
		const id = `${c.categoryId}/${currency}`;
		if (overridden.has(id)) return { ok: false, error: { field: 'catDuplicate', line: i } };
		overridden.add(id);
		categories.push({ categoryId: c.categoryId, amount: toMoney(minor, currency) });
	}
	return {
		ok: true,
		body: {
			...(options.householdId ? { householdId: options.householdId } : {}),
			name,
			removeChargeIds,
			lines,
			...(categories.length > 0 ? { categories } : {})
		}
	};
}

/** The sign of an amount for display: positive, negative or zero. */
export function signOf(minor: bigint): 'positive' | 'negative' | 'zero' {
	return minor > 0n ? 'positive' : minor < 0n ? 'negative' : 'zero';
}

/**
 * A difference formatted with an explicit sign ("+12,00 €", "−3,50 €", "0,00 €"), given the formatter of an
 * amount (so the locale stays out of this module).
 */
export function formatDelta(minor: bigint, format: (abs: bigint) => string): string {
	if (minor === 0n) return format(0n);
	return `${minor > 0n ? '+' : '−'}${format(minor < 0n ? -minor : minor)}`;
}

/** The delta entry of a currency, if the evaluation has one. */
export function deltaFor(delta: ForecastTotals[], currency: string): ForecastTotals | undefined {
	return delta.find((d) => d.currency === currency);
}
