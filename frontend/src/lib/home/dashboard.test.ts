import { describe, expect, it } from 'vitest';
import type { CapStatus } from '#lib/budget/caps.js';
import type { DueItem } from '#lib/ledger/recurring.js';
import { capsAtRisk, nextDueItems, overdueLookback, upcomingWindow } from './dashboard.js';

const eur = (minor: number) => ({ minor: String(minor), currency: 'EUR' });
const status = (id: string, spent: number, cap: number, over = spent > cap): CapStatus => ({
	categoryId: id,
	spent: eur(spent),
	cap: eur(cap),
	remaining: eur(cap - spent),
	over
});
const due = (date: string, state: DueItem['state'], id = 'c'): DueItem => ({
	chargeId: id,
	chargeName: id,
	amount: eur(-1000),
	date,
	graceEnd: date,
	state
});

describe('capsAtRisk', () => {
	it('keeps Caps over or at least 80 % used, over ones first then the most used', () => {
		const got = capsAtRisk([
			status('low', 500, 1000),
			status('eighty', 800, 1000),
			status('ninety', 900, 1000),
			status('over', 1100, 1000),
			status('way-over', 3000, 1000)
		]);
		expect(got.map((c) => c.status.categoryId)).toEqual(['way-over', 'over', 'ninety', 'eighty']);
		expect(got[0]).toMatchObject({ over: true, percent: 100 });
		expect(got[3]).toMatchObject({ over: false, percent: 80 });
	});

	it('treats a zero Cap with spending as over and ignores negative spending', () => {
		const got = capsAtRisk([
			status('zero', 1, 0, false),
			status('refund', -500, 1000),
			status('empty', 0, 0)
		]);
		expect(got.map((c) => c.status.categoryId)).toEqual(['zero']);
		expect(got[0].over).toBe(true);
	});

	it('trusts the server over flag and stops at the limit', () => {
		expect(capsAtRisk([status('a', 10, 1000, true)])[0].over).toBe(true);
		const many = Array.from({ length: 8 }, (_, i) => status(`c${i}`, 1000 + i, 1000));
		expect(capsAtRisk(many)).toHaveLength(5);
		expect(capsAtRisk(many, 80, 2).map((c) => c.status.categoryId)).toEqual(['c7', 'c6']);
	});
});

describe('nextDueItems', () => {
	it('lists the overdue items first, then the open ones, by date', () => {
		const got = nextDueItems(
			[due('2026-12-05', 'upcoming', 'b'), due('2026-11-20', 'matched')],
			[
				due('2026-11-01', 'overdue', 'o2'),
				due('2026-11-18', 'due', 'a'),
				due('2026-11-12', 'skipped'),
				due('2026-10-01', 'overdue', 'o1')
			]
		);
		expect(got.items.map((i) => i.chargeId)).toEqual(['o1', 'o2', 'a', 'b']);
		expect(got.overdue).toBe(2);
	});

	it('shows no count when the lookback failed, and stops at the limit', () => {
		const items = ['05', '01', '04', '02', '03', '06'].map((d) => due(`2026-12-${d}`, 'upcoming'));
		const got = nextDueItems(items, null, 3);
		expect(got.overdue).toBeNull();
		expect(got.items.map((i) => i.date)).toEqual(['2026-12-01', '2026-12-02', '2026-12-03']);
	});

	it('keeps an item met in both windows once', () => {
		const it2 = due('2026-11-19', 'due');
		expect(nextDueItems([it2], [it2]).items).toHaveLength(1);
	});
});

describe('windows', () => {
	it('look a month ahead and a year back', () => {
		expect(upcomingWindow('2026-11-19')).toEqual({ from: '2026-11-19', to: '2026-12-19' });
		expect(overdueLookback('2026-11-19')).toEqual({ from: '2025-11-19', to: '2026-11-18' });
	});
});
