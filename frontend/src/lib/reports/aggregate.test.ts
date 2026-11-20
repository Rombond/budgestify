import { describe, expect, it } from 'vitest';
import {
	lastMonths,
	rangeLength,
	sumMemberSavings,
	sumMinor,
	sumPlan,
	sumSpending,
	validRange
} from './aggregate.js';

const m = (minor: number) => ({ minor: String(minor), currency: 'CAD' });

describe('range', () => {
	it('counts months inclusively and enforces the 60 month cap', () => {
		expect(rangeLength('2026-01', '2026-01')).toBe(1);
		expect(rangeLength('2025-11', '2026-02')).toBe(4);
		expect(rangeLength('2026-02', '2026-01')).toBe(0);
		expect(validRange('2021-12', '2026-11')).toBe(true);
		expect(validRange('2021-11', '2026-11')).toBe(false);
		expect(validRange('bad', '2026-11')).toBe(false);
	});
	it('defaults to the last months', () => {
		expect(lastMonths('2026-11', 6)).toEqual({ from: '2026-06', to: '2026-11' });
	});
});

describe('sums', () => {
	it('adds minor units exactly', () => {
		expect(sumMinor([m(100), m(-30)])).toBe(70n);
	});
	it('sums spending by category, expenses first, biggest first', () => {
		const rows = sumSpending([
			{
				categories: [
					{ categoryId: 'a', kind: 'expense', own: m(10), total: m(30) },
					{ categoryId: 'b', kind: 'expense', own: m(50), total: m(50) },
					{ kind: 'income', own: m(900), total: m(900) }
				]
			},
			{ categories: [{ categoryId: 'a', kind: 'expense', own: m(30), total: m(40) }] }
		]);
		expect(rows.map((r) => [r.categoryId, r.kind, r.own, r.total])).toEqual([
			['a', 'expense', 40n, 70n],
			['b', 'expense', 50n, 50n],
			[undefined, 'income', 900n, 900n]
		]);
	});
	it('sums planned against actual', () => {
		const rows = sumPlan([
			{ rows: [{ categoryId: 'a', kind: 'expense', planned: m(100), actual: m(80) }] },
			{ rows: [{ categoryId: 'a', kind: 'expense', planned: m(100), actual: m(130) }] }
		]);
		expect(rows).toEqual([{ categoryId: 'a', kind: 'expense', planned: 200n, actual: 210n }]);
	});
	it('sums Member savings', () => {
		const rows = sumMemberSavings([
			{ members: [{ memberId: 'u1', name: 'A', total: { savings: m(100) } }] },
			{ members: [{ memberId: 'u1', name: 'A', total: { savings: m(-30) } }] }
		]);
		expect(rows).toEqual([{ memberId: 'u1', name: 'A', savings: 70n }]);
	});
});
