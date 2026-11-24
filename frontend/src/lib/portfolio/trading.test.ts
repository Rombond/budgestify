import { describe, expect, it } from 'vitest';
import { inTrading, tradingRate, tradingSeries } from './trading.js';

describe('quote currency', () => {
	it('reads the rate off a Price, none without a quote', () => {
		expect(tradingRate({ price: '210', tradingPrice: '150' })).toBeCloseTo(150 / 210);
		expect(tradingRate({ price: '210' })).toBeUndefined();
		expect(tradingRate(undefined)).toBeUndefined();
	});
	it('charts the quote closes and drops points without one', () => {
		const got = tradingSeries([
			{ date: '2026-11-20', price: '200', source: 'connector' },
			{ date: '2026-11-21', price: '210', tradingPrice: '150', source: 'yahoo' }
		]);
		expect(got).toEqual([
			{ date: '2026-11-21', price: '150', tradingPrice: '150', source: 'yahoo' }
		]);
	});
	it('converts an amount for reading', () => {
		expect(inTrading({ minor: '10088', currency: 'CAD' }, 150 / 210, 'USD')).toEqual({
			minor: '7206',
			currency: 'USD'
		});
	});
});
