import { describe, expect, it } from 'vitest';
import {
	chartPoints,
	HISTORY_PERIODS,
	nearestIndex,
	niceTicks,
	scaleY,
	formatRatio,
	HISTORY_CAP,
	isOversell,
	localeDecimal,
	tickFormat,
	historyFrom,
	linePath,
	operationFields,
	parseDecimal,
	roomPercent,
	withinCap
} from './format.js';
import { buildOperation, emptyForm, formOf, type Operation } from './operation.js';

describe('formatRatio', () => {
	it('shows a ratio as a percentage', () => {
		expect(formatRatio('0.4925')).toContain('49.25');
		expect(formatRatio('-0.1')).toContain('10.00');
		expect(formatRatio(undefined)).toBe('');
	});
});

describe('parseDecimal', () => {
	it('accepts positive decimals up to 12 places', () => {
		expect(parseDecimal('1.5')).toBe('1.5');
		expect(parseDecimal(' 12.123456789012 ')).toBe('12.123456789012');
		expect(parseDecimal('0')).toBeNull();
		expect(parseDecimal('-1')).toBeNull();
		expect(parseDecimal('1.1234567890123')).toBeNull();
		expect(parseDecimal('abc')).toBeNull();
	});
	it('follows the locale decimal and refuses grouping', () => {
		expect(parseDecimal('1,000')).toBeNull();
		expect(parseDecimal('1,5')).toBeNull();
		expect(parseDecimal('1.5')).toBe('1.5');
		expect(parseDecimal('1,5', ',')).toBe('1.5');
		expect(parseDecimal('1.000', ',')).toBeNull();
		expect(parseDecimal('1 000')).toBeNull();
	});
});

describe('operationFields', () => {
	it('matches what the API takes per kind', () => {
		expect(operationFields('buy')).toMatchObject({
			security: true,
			price: true,
			amount: false,
			fees: true
		});
		expect(operationFields('split')).toMatchObject({ quantity: true, price: false, amount: false });
		expect(operationFields('contribution')).toMatchObject({ security: false, amount: true });
	});
});

describe('history range', () => {
	it('goes back by days or whole months', () => {
		expect(historyFrom('2026-03-02', 'day', 90)).toBe('2025-12-02');
		expect(historyFrom('2026-03-15', 'month', 12)).toBe('2025-03-01');
		expect(historyFrom('2026-01-15', 'month', 1)).toBe('2025-12-01');
	});
	it('has no cap overrun', () => {
		expect(withinCap('day', HISTORY_CAP.day)).toBe(false);
		expect(withinCap('month', 120)).toBe(false);
	});
});

describe('chart', () => {
	it('scales values into the box, oldest left, highest top', () => {
		const pts = chartPoints([0n, 50n, 100n], 108, 108, 8);
		expect(pts[0]).toEqual({ x: 8, y: 100 });
		expect(pts[2]).toEqual({ x: 100, y: 8 });
		expect(linePath(pts)).toBe('M8.0 100.0 L54.0 54.0 L100.0 8.0');
	});
	it('draws flat and single values in the middle', () => {
		expect(chartPoints([5n, 5n], 100, 100, 0).map((p) => p.y)).toEqual([50, 50]);
		expect(chartPoints([5n], 100, 100, 0)).toEqual([{ x: 50, y: 50 }]);
		expect(linePath([])).toBe('');
	});
});

describe('roomPercent', () => {
	it('clamps and handles no limit', () => {
		expect(roomPercent(2500n, 10000n)).toBe(25);
		expect(roomPercent(20000n, 10000n)).toBe(100);
		expect(roomPercent(1n, null)).toBe(0);
		expect(roomPercent(-5n, 100n)).toBe(0);
		expect(roomPercent(5n, 0n)).toBe(100);
		expect(roomPercent(0n, 0n)).toBe(0);
	});
});

describe('buildOperation', () => {
	const today = '2026-11-19';
	it('builds a buy without an amount', () => {
		const form = {
			...emptyForm(today),
			securityId: 's1',
			quantity: '2.5',
			price: '10.5',
			fees: '1.99'
		};
		const res = buildOperation(form, 'CAD', '.', today);
		expect(res).toEqual({
			ok: true,
			input: {
				kind: 'buy',
				date: today,
				securityId: 's1',
				quantity: '2.5',
				price: '10.5',
				fees: { minor: '199', currency: 'CAD' }
			}
		});
	});
	it('builds a contribution with an amount and no security', () => {
		const form = { ...emptyForm(today), kind: 'contribution' as const, amount: '100' };
		const res = buildOperation(form, 'CAD', '.', today);
		expect(res.ok && res.input).toEqual({
			kind: 'contribution',
			date: today,
			amount: { minor: '10000', currency: 'CAD' }
		});
	});
	it('refuses what the API would', () => {
		const buy = { ...emptyForm(today), securityId: 's1', quantity: '1', price: '1' };
		expect(buildOperation({ ...buy, date: '2026-11-20' }, 'CAD', '.', today)).toEqual({
			ok: false,
			error: 'invest.error.date'
		});
		expect(buildOperation({ ...buy, securityId: '' }, 'CAD', '.', today)).toMatchObject({
			error: 'invest.error.security'
		});
		expect(buildOperation({ ...buy, quantity: '0' }, 'CAD', '.', today)).toMatchObject({
			error: 'invest.error.quantity'
		});
		expect(buildOperation({ ...buy, price: '' }, 'CAD', '.', today)).toMatchObject({
			error: 'invest.error.price'
		});
		const div = { ...emptyForm(today), kind: 'dividend' as const, securityId: 's1', amount: '0' };
		expect(buildOperation(div, 'CAD', '.', today)).toMatchObject({ error: 'invest.error.amount' });
	});
});

describe('formOf', () => {
	it('round-trips an Operation into the form', () => {
		const op: Operation = {
			id: 'o1',
			accountId: 'a',
			kind: 'sell',
			date: '2026-01-02',
			securityId: 's1',
			quantity: '1.5',
			price: '20',
			amount: { minor: '3000', currency: 'CAD' },
			fees: { minor: '150', currency: 'CAD' }
		};
		expect(formOf(op, ',')).toMatchObject({ quantity: '1,5', amount: '', fees: '1,50' });
	});
});

describe('localeDecimal and isOversell', () => {
	it('swaps the separator only', () => {
		expect(localeDecimal('1.5', ',')).toBe('1,5');
		expect(localeDecimal('1.5', '.')).toBe('1.5');
		expect(localeDecimal(undefined, ',')).toBe('');
	});
	it('recognises the oversell conflict only', () => {
		expect(isOversell('conflict: a sale would exceed the quantity held')).toBe(true);
		expect(isOversell('conflict: the account is archived')).toBe(false);
		expect(isOversell(undefined)).toBe(false);
	});
});

describe('net worth chart helpers', () => {
	it('keeps every quick period within the API cap', () => {
		for (const p of HISTORY_PERIODS) expect(withinCap(p.interval, p.steps)).toBe(true);
	});

	it('picks round ticks covering the data', () => {
		expect(niceTicks(0, 100, 5)).toEqual([0, 25, 50, 75, 100]);
		const t = niceTicks(1234, 9876, 4);
		expect(t[0]).toBeLessThanOrEqual(1234);
		expect(t[t.length - 1]).toBeGreaterThanOrEqual(9876);
		expect(t.length).toBeLessThanOrEqual(7);
	});

	it('gives a flat series a range, and handles negatives', () => {
		const flat = niceTicks(500, 500);
		expect(flat.length).toBeGreaterThan(1);
		expect(flat[0]).toBeLessThan(500);
		expect(niceTicks(-300, 200)[0]).toBeLessThanOrEqual(-300);
		expect(niceTicks(NaN, 1)).toEqual([]);
		// a zero series is padded by a major unit; the step is never under a minor unit
		expect(niceTicks(0, 0, 4, 100)).toEqual([-100, 0, 100]);
		expect(niceTicks(0, 3, 4).every((v) => Number.isInteger(v))).toBe(true);
	});

	it('finds the nearest point and scales y', () => {
		expect(nearestIndex([0, 10, 20], 14)).toBe(1);
		expect(nearestIndex([], 3)).toBe(-1);
		expect(scaleY(0, 0, 100, 200, 10)).toBe(210);
		expect(scaleY(100, 0, 100, 200, 10)).toBe(10);
	});
});

describe('tickFormat', () => {
	it('keeps the decimals the step needs', () => {
		expect(tickFormat(5000, 20000, 2)).toEqual({ compact: false, fraction: 0 });
		expect(tickFormat(25, 100, 2)).toEqual({ compact: false, fraction: 2 });
		expect(tickFormat(50, 200, 2)).toEqual({ compact: false, fraction: 1 });
		expect(tickFormat(500_000, 4_000_000, 2)).toEqual({ compact: true, fraction: 0 });
		expect(tickFormat(250_000, 4_000_000, 2)).toEqual({ compact: true, fraction: 1 });
	});
});
