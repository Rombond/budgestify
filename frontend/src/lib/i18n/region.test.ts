import { describe, expect, it } from 'vitest';
import { amountText, parseAmount } from '#lib/ledger/money.js';
import { regionalTag } from './index.svelte.js';
import { regionCurrency } from './region.js';

describe('regional formats', () => {
	it('take the region of the browser for the language in use', () => {
		expect(regionalTag('fr', ['en-CA', 'fr-CA', 'fr'], 'fr-FR')).toBe('fr-CA');
		expect(regionalTag('en', ['fr-CA', 'fr'], 'en-US')).toBe('en-US');
		expect(regionalTag('fr', ['fr'], 'fr-FR')).toBe('fr-FR');
	});

	it('propose the currency of the region', () => {
		expect(regionCurrency('fr-CA')).toBe('CAD');
		expect(regionCurrency('fr-FR')).toBe('EUR');
		expect(regionCurrency('fr')).toBe('');
	});

	it('read back an amount written in Canadian French', () => {
		const shown = new Intl.NumberFormat('fr-CA', { minimumFractionDigits: 2 }).format(1234.5);
		expect(parseAmount(shown, 'CAD', ',')).toBe(123450n);
		expect(parseAmount(amountText(123450n, 'CAD', ','), 'CAD', ',')).toBe(123450n);
	});
});
