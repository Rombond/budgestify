// The month a budget screen looks at, as YYYY-MM (the API's BudgetMonth).
import { civilDate } from '#lib/zone.js';

const MONTH = /^(19[0-9]{2}|2[01][0-9]{2}|2200)-(0[1-9]|1[0-2])$/;

/** Whether text is a month the API accepts (1900-01 to 2200-12). */
export function validMonth(text: string | null | undefined): text is string {
	return !!text && MONTH.test(text);
}

/** The month of an instant, in the picked Household's time zone (else the browser's). */
export function monthOf(d: Date = new Date()): string {
	return civilDate(d).slice(0, 7);
}

/** The month `delta` months after (or before) `month`. */
export function shiftMonth(month: string, delta: number): string {
	const [y, m] = month.split('-').map(Number);
	const total = y * 12 + (m - 1) + delta;
	return `${Math.floor(total / 12)}-${String((total % 12) + 1).padStart(2, '0')}`;
}

/** The month from a ?month= param, or the current one when absent or malformed. */
export function monthFromParams(
	params: { get(name: string): string | null },
	now: Date = new Date()
): string {
	const m = params.get('month');
	return validMonth(m) ? m : monthOf(now);
}

/** The first day of a month, YYYY-MM-DD. */
export function firstDay(month: string): string {
	return `${month}-01`;
}
