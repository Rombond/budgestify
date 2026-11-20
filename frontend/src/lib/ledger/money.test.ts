import { describe, expect, it } from 'vitest';
import { formatMoney } from '#lib/i18n/format.js';
import {
	amountInput,
	amountPlaceholder,
	amountText,
	minorDigits,
	parseAmount,
	parseRate
} from './money.js';

describe('minorDigits', () => {
	it('follows ISO 4217 (the server table), not CLDR', () => {
		expect(minorDigits('EUR')).toBe(2);
		expect(minorDigits('HUF')).toBe(2);
		expect(minorDigits('IQD')).toBe(3);
		expect(minorDigits('JPY')).toBe(0);
		expect(minorDigits('XXX')).toBeUndefined();
	});
});

describe('parseAmount', () => {
	it('turns typed amounts into minor units', () => {
		expect(parseAmount('12', 'EUR')).toBe(1200n);
		expect(parseAmount('12.5', 'EUR')).toBe(1250n);
		expect(parseAmount('12,05', 'EUR')).toBe(1205n);
		expect(parseAmount('1 234,56', 'EUR')).toBe(123456n);
		expect(parseAmount('1,234.56', 'EUR')).toBe(123456n);
		expect(parseAmount('1.234.567,89', 'EUR')).toBe(123456789n);
		expect(parseAmount('-3.10', 'EUR')).toBe(-310n);
		expect(parseAmount('.5', 'EUR')).toBe(50n);
		expect(parseAmount('5.', 'EUR')).toBe(500n);
	});

	it('follows the currency minor digits', () => {
		expect(parseAmount('1500', 'JPY')).toBe(1500n);
		expect(parseAmount('1.5', 'JPY')).toBeNull();
		expect(parseAmount('12.50', 'HUF')).toBe(1250n);
		expect(parseAmount('1.5', 'IQD')).toBe(1500n);
		expect(parseAmount('1.2345', 'IQD')).toBeNull();
	});

	it('reads "1,234" in a 3-digit currency with the language decimal separator, or refuses it', () => {
		expect(parseAmount('1,234', 'IQD')).toBeNull();
		expect(parseAmount('1,234', 'IQD', ',')).toBe(1234n);
		expect(parseAmount('1,234', 'IQD', '.')).toBe(1234000n);
		expect(parseAmount('1.234', 'IQD', '.')).toBe(1234n);
		expect(parseAmount('1,234.5', 'IQD')).toBe(1234500n);
	});

	it('is exact over the whole int64 range', () => {
		expect(parseAmount('0.29', 'EUR')).toBe(29n);
		expect(parseAmount('92233720368547758.07', 'EUR')).toBe(9223372036854775807n);
		expect(parseAmount('-92233720368547758.08', 'EUR')).toBe(-9223372036854775808n);
	});

	it('refuses what is not an amount', () => {
		for (const s of [
			'',
			'.',
			'-',
			'abc',
			'1.234',
			'1,2,3',
			'12,34,56',
			'--1',
			'1e3',
			'92233720368547758.08'
		]) {
			expect(parseAmount(s, 'EUR'), s).toBeNull();
		}
		expect(parseAmount('1', 'XXX')).toBeNull();
	});
});

describe('amountInput', () => {
	it('round-trips with parseAmount', () => {
		expect(amountInput(-310n, 'EUR')).toBe('-3.10');
		expect(amountInput(5n, 'EUR')).toBe('0.05');
		expect(amountInput(1500n, 'JPY')).toBe('1500');
		expect(amountInput(1234n, 'IQD')).toBe('1.234');
		expect(parseAmount(amountInput(123456n, 'EUR'), 'EUR')).toBe(123456n);
		expect(amountPlaceholder('HUF')).toBe('0.00');
		expect(amountPlaceholder('EUR', ',')).toBe('0,00');
	});
});

describe('formatMoney', () => {
	it('uses the ISO 4217 digits', () => {
		expect(formatMoney(1250n, 'HUF')).toContain('12.50');
		expect(formatMoney(1234n, 'IQD')).toContain('1.234');
		expect(formatMoney(-9223372036854775808n, 'EUR')).toContain('92,233,720,368,547,758.08');
	});
});

describe('parseRate', () => {
	it('normalises and validates a rate', () => {
		expect(parseRate('1,25')).toBe('1.25');
		expect(parseRate(' 0.9 ')).toBe('0.9');
		expect(parseRate('0')).toBeNull();
		expect(parseRate('-1')).toBeNull();
		expect(parseRate('abc')).toBeNull();
	});
});

describe('amountText', () => {
	it('round-trips with parseAmount in the language separator', () => {
		expect(amountText(1250n, 'EUR', ',')).toBe('12,50');
		expect(parseAmount(amountText(1250n, 'EUR', ','), 'EUR', ',')).toBe(1250n);
		expect(amountText(12500n, 'KWD', ',')).toBe('12,500');
		expect(parseAmount(amountText(12500n, 'KWD', ','), 'KWD', ',')).toBe(12500n);
		expect(parseAmount(amountText(12500n, 'KWD', '.'), 'KWD', '.')).toBe(12500n);
		expect(amountText(1500n, 'JPY', ',')).toBe('1500');
	});
});
