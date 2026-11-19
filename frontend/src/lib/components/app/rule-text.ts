// A Schedule as a sentence in the current language ("Every month on day 5, until Dec 31, 2026").
import { formatDate } from '#lib/i18n/format.js';
import { t } from '#lib/i18n/index.svelte.js';
import { ruleSummary, type Schedule } from '#lib/ledger/recurring.js';

const at = (date: string) => `${date}T00:00:00`;

export function ruleText(s: Schedule): string {
	const r = ruleSummary(s, {
		weekday: (d) => formatDate(at(d), { weekday: 'long' }),
		dayOfMonth: (d) => formatDate(at(d), { day: 'numeric' }),
		monthDay: (d) => formatDate(at(d), { month: 'long', day: 'numeric' }),
		month: (d) => formatDate(at(d), { month: 'long' }),
		date: (d) => formatDate(at(d))
	});
	const main = t(r.key, r.values);
	return r.until ? `${main}, ${t(r.until.key, r.until.values)}` : main;
}
