import { describe, expect, it } from 'vitest';
import { inTrading, tradingDayChange, tradingRate, tradingSeries } from './trading.js';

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
	it('takes the day change from the trading prices, so the exchange rate does not move it', () => {
		// flat in USD while USD/CAD moved: no change, whatever the CAD Prices did
		expect(
			tradingDayChange(
				'2',
				{ price: '212', tradingPrice: '150' },
				{ price: '210', tradingPrice: '150' },
				'USD'
			)
		).toEqual({ change: { minor: '0', currency: 'USD' }, ratio: 0 });
		const up = tradingDayChange(
			'2',
			{ price: '214.2', tradingPrice: '153' },
			{ price: '210', tradingPrice: '150' },
			'USD'
		);
		expect(up?.change).toEqual({ minor: '600', currency: 'USD' });
		expect(up?.ratio).toBeCloseTo(0.02);
		expect(
			tradingDayChange('2', { price: '212', tradingPrice: '150' }, { price: '210' }, 'USD')
		).toBeUndefined();
	});
	it('converts an amount for reading', () => {
		expect(inTrading({ minor: '10088', currency: 'CAD' }, 150 / 210, 'USD')).toEqual({
			minor: '7206',
			currency: 'USD'
		});
	});
});
