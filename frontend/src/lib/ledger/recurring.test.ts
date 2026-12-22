import { describe, expect, it } from 'vitest';
import {
	addDays,
	dueActions,
	groupByDate,
	inputOfCharge,
	isMonth,
	monthWindow,
	overdueWindow,
	ruleSummary,
	shiftMonth,
	type DueItem,
	type RecurringCharge
} from './recurring.js';

const names = {
	weekday: (d: string) => `wd(${d})`,
	dayOfMonth: (d: string) => `dom(${d})`,
	monthDay: (d: string) => `md(${d})`,
	month: (d: string) => `m(${d})`,
	date: (d: string) => `d(${d})`
};

describe('ruleSummary', () => {
	it('names the day from the start date by unit', () => {
		expect(ruleSummary({ every: 1, unit: 'day', start: '2026-01-05' }, names)).toEqual({
			key: 'recurring.rule.day',
			values: { every: 1, mode: 'fixed' }
		});
		expect(ruleSummary({ every: 2, unit: 'week', start: '2026-01-05' }, names).values).toEqual({
			every: 2,
			mode: 'fixed',
			on: 'wd(2026-01-05)'
		});
		expect(
			ruleSummary(
				{ every: 1, unit: 'month', dayMode: 'last_business_day', start: '2026-01-30' },
				names
			)
		).toEqual({
			key: 'recurring.rule.month',
			values: { every: 1, mode: 'last_business_day', on: 'dom(2026-01-30)' }
		});
		expect(ruleSummary({ every: 1, unit: 'year', start: '2026-03-05' }, names).values.on).toBe(
			'md(2026-03-05)'
		);
		expect(
			ruleSummary({ every: 1, unit: 'year', dayMode: 'last_day', start: '2026-02-28' }, names)
				.values.on
		).toBe('m(2026-02-28)');
	});

	it('says how the rule ends', () => {
		const s = { every: 1, unit: 'month', start: '2026-01-01' } as const;
		expect(ruleSummary({ ...s, end: '2026-12-31' }, names).until).toEqual({
			key: 'recurring.rule.until',
			values: { date: 'd(2026-12-31)' }
		});
		expect(ruleSummary({ ...s, count: 12 }, names).until).toEqual({
			key: 'recurring.rule.times',
			values: { count: 12 }
		});
		expect(ruleSummary(s, names).until).toBeUndefined();
	});
});

describe('dates', () => {
	it('adds days and months across boundaries', () => {
		expect(addDays('2026-03-01', -1)).toBe('2026-02-28');
		expect(addDays('2024-02-28', 1)).toBe('2024-02-29');
		expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
		expect(shiftMonth('2026-01', -1)).toBe('2025-12');
		expect(shiftMonth('2026-12', 1)).toBe('2027-01');
		expect(isMonth('2026-11')).toBe(true);
		expect(isMonth('2026-13')).toBe(false);
		expect(isMonth('1899-12')).toBe(false);
		expect(isMonth('2201-01')).toBe(false);
	});

	it('computes the window of a month with its margin', () => {
		expect(monthWindow('2026-02')).toEqual({ from: '2026-02-01', to: '2026-02-28' });
		expect(monthWindow('2026-02', 3)).toEqual({ from: '2026-01-29', to: '2026-03-03' });
		expect(overdueWindow('2026-03')).toEqual({ from: '2025-03-01', to: '2026-02-28' });
	});
});

describe('due items', () => {
	const item = (chargeId: string, date: string): DueItem => ({
		chargeId,
		chargeName: chargeId,
		amount: { minor: '-100', currency: 'EUR' },
		date,
		graceEnd: date,
		state: 'upcoming'
	});

	it('groups by date in order, keeping the order of a day', () => {
		const g = groupByDate([
			item('b', '2026-01-02'),
			item('a', '2026-01-01'),
			item('c', '2026-01-02')
		]);
		expect(g.map((x) => [x.date, x.items.map((i) => i.chargeId)])).toEqual([
			['2026-01-01', ['a']],
			['2026-01-02', ['b', 'c']]
		]);
	});

	it('lists the actions of a state', () => {
		expect(dueActions('overdue')).toEqual(['match', 'skip']);
		expect(dueActions('matched')).toEqual(['unmatch']);
		expect(dueActions('skipped')).toEqual(['unskip']);
	});
});

describe('inputOfCharge', () => {
	const charge: RecurringCharge = {
		id: 'c',
		name: 'Tyres',
		amount: { minor: '-120000', currency: 'EUR' },
		currentAmount: { minor: '-120000', currency: 'EUR' },
		shared: false,
		schedule: { every: 1, unit: 'year', dayMode: 'fixed', start: '2026-12-01', count: 1 },
		provisionFrom: '2026-09-10',
		graceDays: 3,
		archived: false,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	};
	it('keeps the Provision start when archiving, because a PUT replaces', () => {
		expect(inputOfCharge(charge, true)).toMatchObject({
			provisionFrom: '2026-09-10',
			archived: true
		});
	});
	it('leaves out what the charge does not have', () => {
		const got = inputOfCharge({ ...charge, provisionFrom: undefined }, false);
		expect('provisionFrom' in got).toBe(false);
		expect('accountId' in got).toBe(false);
	});
});
