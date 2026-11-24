import { describe, expect, it } from 'vitest';
import { inRange, periodReturn, rangeStart } from './range.js';

describe('rangeStart', () => {
	it('goes back whole months and clamps the day', () => {
		expect(rangeStart('2026-11-24', '1m')).toBe('2026-10-24');
		expect(rangeStart('2026-11-24', '6m')).toBe('2026-05-24');
		expect(rangeStart('2026-03-31', '1m')).toBe('2026-02-28');
		expect(rangeStart('2026-01-15', '3m')).toBe('2025-10-15');
		expect(rangeStart('2026-11-24', '5y')).toBe('2021-11-24');
		expect(rangeStart('2026-11-24', 'all')).toBe('');
	});
});

describe('inRange', () => {
	const prices = [
		{ date: '2025-01-01', price: '1' },
		{ date: '2026-06-01', price: '2' },
		{ date: '2026-11-20', price: '3' }
	];
	it('keeps the prices of the range, all of them for "all"', () => {
		expect(inRange(prices, '2026-11-24', '6m').map((p) => p.price)).toEqual(['2', '3']);
		expect(inRange(prices, '2026-11-24', '1m').map((p) => p.price)).toEqual(['3']);
		expect(inRange(prices, '2026-11-24', 'all')).toHaveLength(3);
	});
});

describe('periodReturn', () => {
	it('is the move over the first price', () => {
		expect(
			periodReturn([
				{ date: 'a', price: '100' },
				{ date: 'b', price: '110' }
			])
		).toBeCloseTo(0.1);
		expect(
			periodReturn([
				{ date: 'a', price: '50' },
				{ date: 'b', price: '40' }
			])
		).toBeCloseTo(-0.2);
	});
	it('is null without two prices', () => {
		expect(periodReturn([])).toBeNull();
		expect(periodReturn([{ date: 'a', price: '1' }])).toBeNull();
	});
});
