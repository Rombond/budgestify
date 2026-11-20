import { describe, expect, it } from 'vitest';
import {
	acceptBody,
	draftOfSuggestion,
	canCreateRule,
	draftSchedule,
	suggestionKey,
	type ChargeSuggestion
} from './charge-suggestions.js';

const s: ChargeSuggestion = {
	scope: 'personal',
	nextStart: '2026-12-05',
	shared: false,
	merchantKey: 'NETFLIX',
	merchant: 'Netflix',
	sign: 'out',
	accountId: 'a1',
	amount: { minor: '-1699', currency: 'CAD' },
	amountFixed: true,
	categoryId: 'subs',
	schedule: { every: 1, unit: 'month', start: '2026-07-05', dayMode: 'fixed' },
	graceDays: 3,
	occurrences: 5,
	from: '2026-07-05',
	to: '2026-11-05',
	pastLines: 5
};

describe('charge suggestions', () => {
	it('keys a suggestion by Merchant, sign and Account', () => {
		expect(suggestionKey(s)).toBe('personal|NETFLIX|out|a1');
	});
	it('starts the form from the suggestion', () => {
		const d = draftOfSuggestion(s);
		expect(d).toMatchObject({
			name: 'Netflix',
			accountId: 'a1',
			categoryId: 'subs',
			graceDays: 3,
			shared: false
		});
		expect(d.amount).toEqual(s.amount);
		expect(d.schedule.start).toBe('2026-07-05');
	});
	it('asks for a rule only when the edited charge has a category', () => {
		const charge = { name: 'Streaming', amount: s.amount, schedule: s.schedule };
		expect(acceptBody(s, charge, { matchPast: true, createRule: true })).toMatchObject({
			matchPast: true,
			createRule: false,
			merchantKey: 'NETFLIX'
		});
		expect(
			acceptBody(s, { ...charge, categoryId: 'subs' }, { matchPast: false, createRule: true })
		).toMatchObject({ matchPast: false, createRule: true });
	});
	it('starts the schedule on the first line only when the past lines are matched', () => {
		expect(draftSchedule(s, true).start).toBe('2026-07-05');
		expect(draftSchedule(s, false).start).toBe('2026-12-05');
		expect(draftOfSuggestion(s, false).schedule.start).toBe('2026-12-05');
	});
	it('offers no rule for lines that are the User alone inside a Household', () => {
		expect(canCreateRule({ shared: false })).toBe(true);
		expect(canCreateRule({ householdId: 'h1', shared: true })).toBe(true);
		expect(canCreateRule({ householdId: 'h1', shared: false })).toBe(false);
		const charge = { name: 'x', amount: s.amount, schedule: s.schedule, categoryId: 'subs' };
		const own = { ...s, householdId: 'h1', shared: false };
		expect(acceptBody(own, charge, { matchPast: true, createRule: true }).createRule).toBe(false);
	});
});
