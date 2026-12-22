// Pure helpers of the Recurring charge screens: a Schedule as a sentence, the Due item window of a month, and
// Due items grouped by date. Dates are YYYY-MM-DD strings; arithmetic is done in UTC so no time zone shifts a day.
import type { components } from '#lib/api/schema.js';

export type Schedule = components['schemas']['Schedule'];
/** A Schedule as sent: dayMode may be left out (fixed). */
export type ScheduleInput = Omit<Schedule, 'dayMode'> & { dayMode?: Schedule['dayMode'] };
export type RecurringCharge = components['schemas']['RecurringCharge'];
export type DueItem = components['schemas']['DueItem'];
export type DueState = DueItem['state'];

export type RecurringChargeInput = components['schemas']['RecurringChargeInput'];

/**
 * A PUT body that replaces a charge with itself but for `archived`. A PUT replaces, so every optional field the
 * form can set (the Provision start included) has to travel or it would be cleared.
 */
export function inputOfCharge(c: RecurringCharge, archived: boolean): RecurringChargeInput {
	return {
		name: c.name,
		amount: c.amount,
		schedule: c.schedule,
		...(c.accountId ? { accountId: c.accountId } : {}),
		...(c.categoryId ? { categoryId: c.categoryId } : {}),
		...(c.provisionFrom ? { provisionFrom: c.provisionFrom } : {}),
		setAside: c.setAside ?? false,
		graceDays: c.graceDays,
		archived
	};
}

/** The next amount planned after `today`, if any. */
export function nextAmount(c: RecurringCharge, today: string) {
	return c.amounts?.find((a) => a.from && a.from > today);
}

/** Whether setting a charge aside every month changes anything: not one already due every month or more often. */
export function canSetAside(f: {
	kind: string;
	unit: string;
	every: string;
	ends: string;
}): boolean {
	if (f.kind !== 'spending') return false;
	return f.ends !== 'never' || f.unit === 'year' || (f.unit === 'month' && Number(f.every) > 1);
}

/** Grace days of a new charge. */
export const DEFAULT_GRACE_DAYS = 3;

/** The dates the server accepts in a Schedule (and the bounds of a date field). */
export const DATE_MIN = '1900-01-01';
export const DATE_MAX = '2200-12-31';

/** How far back the Overdue section looks for Due items still unsettled. */
export const OVERDUE_LOOKBACK_DAYS = 365;

/** Message keys of a summary, so this module stays free of the i18n runtime. */
export type RuleKey =
	'recurring.rule.day' | 'recurring.rule.week' | 'recurring.rule.month' | 'recurring.rule.year';

export type RuleSummary = {
	key: RuleKey;
	values: Record<string, string | number>;
	/** How the rule ends, if it does. */
	until?:
		| { key: 'recurring.rule.until'; values: { date: string } }
		| { key: 'recurring.rule.times'; values: { count: number } };
};

/** Formatters of the start date's parts in the current language ("Monday", "March 5"). */
export type DateNames = {
	weekday: (date: string) => string;
	dayOfMonth: (date: string) => string;
	monthDay: (date: string) => string;
	month: (date: string) => string;
	date: (date: string) => string;
};

/**
 * A Schedule as a message and its values: "every 2 weeks on Monday", "every month on the last business day",
 * "every year on March 5", plus how it ends (until a date, or a number of times). `mode` is the Schedule's dayMode
 * (fixed when absent); `on` is the day named from the start date.
 */
export function ruleSummary(s: ScheduleInput, names: DateNames): RuleSummary {
	const mode = s.dayMode ?? 'fixed';
	const values: Record<string, string | number> = { every: s.every, mode };
	if (s.unit === 'week') values.on = names.weekday(s.start);
	if (s.unit === 'month') values.on = names.dayOfMonth(s.start);
	if (s.unit === 'year') {
		// a yearly last day names its month ("on the last day of February")
		values.on = mode === 'fixed' ? names.monthDay(s.start) : names.month(s.start);
	}
	const out: RuleSummary = { key: `recurring.rule.${s.unit}`, values };
	if (s.end) out.until = { key: 'recurring.rule.until', values: { date: names.date(s.end) } };
	else if (s.count) out.until = { key: 'recurring.rule.times', values: { count: s.count } };
	return out;
}

const pad = (n: number) => String(n).padStart(2, '0');
const iso = (d: Date) => `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
const parse = (date: string) => {
	const [y, m, d] = date.split('-').map(Number);
	return new Date(Date.UTC(y, m - 1, d));
};

/** date plus days (negative to go back). */
export function addDays(date: string, days: number): string {
	const d = parse(date);
	d.setUTCDate(d.getUTCDate() + days);
	return iso(d);
}

/** The month (YYYY-MM) of a date. */
export function monthOf(date: string): string {
	return date.slice(0, 7);
}

/** month (YYYY-MM) plus n months. */
export function shiftMonth(month: string, n: number): string {
	const [y, m] = month.split('-').map(Number);
	const d = new Date(Date.UTC(y, m - 1 + n, 1));
	return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}`;
}

/** Whether text is a month, YYYY-MM. */
export function isMonth(text: string): boolean {
	return (
		/^\d{4}-(0[1-9]|1[0-2])$/.test(text) &&
		text >= DATE_MIN.slice(0, 7) &&
		text <= DATE_MAX.slice(0, 7)
	);
}

/**
 * The window of GET /due-items for a month: its first day minus `margin` days to its last day plus `margin` (none
 * by default; the server already returns the Due items whose grace period meets the window).
 */
export function monthWindow(month: string, margin = 0): { from: string; to: string } {
	const first = `${month}-01`;
	const last = addDays(`${shiftMonth(month, 1)}-01`, -1);
	return { from: addDays(first, -margin), to: addDays(last, margin) };
}

/**
 * The window of the Overdue section shown above a month: the year before the month's first day, which the API
 * accepts (at most 400 days). Due items of the month itself are in its own list.
 */
export function overdueWindow(month: string): { from: string; to: string } {
	const first = `${month}-01`;
	return { from: addDays(first, -OVERDUE_LOOKBACK_DAYS), to: addDays(first, -1) };
}

/** Due items grouped by date, in date order (the API sorts them already; the order of each day is kept). */
export function groupByDate(items: DueItem[]): { date: string; items: DueItem[] }[] {
	const groups = new Map<string, DueItem[]>();
	for (const it of items) {
		const g = groups.get(it.date);
		if (g) g.push(it);
		else groups.set(it.date, [it]);
	}
	return [...groups.entries()]
		.sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
		.map(([date, items]) => ({ date, items }));
}

/** What can be done to a Due item in its state. */
export function dueActions(state: DueState): ('match' | 'unmatch' | 'skip' | 'unskip')[] {
	if (state === 'matched') return ['unmatch'];
	if (state === 'skipped') return ['unskip'];
	return ['match', 'skip'];
}
