import { describe, expect, it } from 'vitest';
import {
	EMPTY_FILTERS,
	filtersFromParams,
	filtersToParams,
	isFiltered,
	transactionQuery,
	validRange
} from './filters.js';

describe('transaction filters', () => {
	it('round-trips through URL params and drops malformed dates', () => {
		const f = {
			from: '2026-01-01',
			to: '2026-01-31',
			categoryId: 'c1',
			uncategorised: true,
			owner: 'me' as const,
			sign: 'out' as const,
			noTransfers: true,
			q: 'plumber',
			tag: 'reno',
			accountId: 'a9'
		};
		expect(filtersFromParams(filtersToParams(f))).toEqual(f);
		expect(filtersFromParams(new URLSearchParams('from=yesterday&to=2026-13-01'))).toEqual(
			EMPTY_FILTERS
		);
	});

	it('keeps unrelated params and removes cleared filters', () => {
		const p = filtersToParams(EMPTY_FILTERS, new URLSearchParams('from=2026-01-01&tab=x'));
		expect(p.toString()).toBe('tab=x');
	});

	it('validates the range', () => {
		expect(validRange(EMPTY_FILTERS)).toBe(true);
		expect(validRange({ ...EMPTY_FILTERS, from: '2026-02-01', to: '2026-01-01' })).toBe(false);
		expect(validRange({ ...EMPTY_FILTERS, from: '2026-01-01', to: '2026-01-01' })).toBe(true);
		expect(isFiltered(EMPTY_FILTERS)).toBe(false);
		expect(isFiltered({ ...EMPTY_FILTERS, categoryId: 'x' })).toBe(true);
	});

	it('builds the page query', () => {
		expect(transactionQuery({ accountId: 'a' }, EMPTY_FILTERS)).toEqual({
			limit: 50,
			accountId: 'a'
		});
		expect(
			transactionQuery(
				{ householdId: 'h' },
				{
					from: '2026-01-01',
					to: '',
					categoryId: 'c',
					uncategorised: true,
					owner: 'me' as const,
					sign: 'out' as const,
					noTransfers: true,
					q: 'plumber',
					tag: 'reno',
					accountId: 'a9'
				},
				'next',
				20
			)
		).toEqual({
			limit: 20,
			householdId: 'h',
			from: '2026-01-01',
			categoryId: 'c',
			uncategorised: true,
			owner: 'me',
			sign: 'out',
			excludeTransfers: true,
			accountId: 'a9',
			q: 'plumber',
			tag: 'reno',
			cursor: 'next'
		});
	});
});
