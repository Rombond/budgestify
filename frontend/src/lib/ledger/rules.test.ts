import { describe, expect, it } from 'vitest';
import {
	accountFitsRule,
	hasCondition,
	hasMerchantRule,
	moveRule,
	prefillOf,
	prefillQuery
} from './rules.js';

describe('moveRule', () => {
	it('swaps with the neighbour and stops at the ends', () => {
		expect(moveRule(['a', 'b', 'c'], 1, -1)).toEqual(['b', 'a', 'c']);
		expect(moveRule(['a', 'b', 'c'], 1, 1)).toEqual(['a', 'c', 'b']);
		expect(moveRule(['a', 'b'], 0, -1)).toEqual(['a', 'b']);
		expect(moveRule(['a', 'b'], 1, 1)).toEqual(['a', 'b']);
		expect(moveRule(['a'], 5, -1)).toEqual(['a']);
	});
	it('does not change its input', () => {
		const ids = ['a', 'b'];
		moveRule(ids, 0, 1);
		expect(ids).toEqual(['a', 'b']);
	});
});

describe('hasCondition', () => {
	it('needs one condition; sign any is none', () => {
		expect(hasCondition({})).toBe(false);
		expect(hasCondition({ contains: '  ', sign: 'any' })).toBe(false);
		expect(hasCondition({ sign: 'out' })).toBe(true);
		expect(hasCondition({ accountId: 'a' })).toBe(true);
		expect(hasCondition({ merchantKey: 'IGA' })).toBe(true);
		expect(hasCondition({ merchantKey: ' ' })).toBe(false);
		expect(hasCondition({ amountMax: { minor: '1', currency: 'EUR' } })).toBe(true);
	});
});

describe('prefill', () => {
	it('round-trips a line into the form start', () => {
		const q = prefillQuery(
			{
				description: ' CORNER BAKERY #12 ',
				accountId: 'acc1',
				householdId: 'h1',
				amount: { minor: '-1234' }
			},
			{ householdId: 'h1' }
		);
		expect(prefillOf(new URLSearchParams(q))).toEqual({
			contains: 'CORNER BAKERY #12',
			accountId: 'acc1',
			householdId: 'h1',
			sign: 'out'
		});
		expect(prefillOf(new URLSearchParams('sign=x')).sign).toBe('any');
		expect(
			prefillOf(
				new URLSearchParams(prefillQuery({ description: '', accountId: 'a', amount: { minor: 5 } }))
			).sign
		).toBe('in');
	});
});

describe('accountFitsRule', () => {
	it('keeps a household rule to its joint accounts and a personal rule to the own personal ones', () => {
		expect(accountFitsRule({ householdId: 'h1' }, 'h1', 'u')).toBe(true);
		expect(accountFitsRule({ ownerUserId: 'u' }, 'h1', 'u')).toBe(false);
		expect(accountFitsRule({ householdId: 'h2' }, 'h1', 'u')).toBe(false);
		expect(accountFitsRule({ ownerUserId: 'u' }, '', 'u')).toBe(true);
		expect(accountFitsRule({ ownerUserId: 'x' }, '', 'u')).toBe(false);
		expect(accountFitsRule({ householdId: 'h1' }, '', 'u')).toBe(false);
	});
	it('drops the account of a personal line shared with a household from the prefill', () => {
		const tx = { description: 'x', accountId: 'a', householdId: 'h1', amount: { minor: '-1' } };
		expect(new URLSearchParams(prefillQuery(tx, { ownerUserId: 'u' }, 'u')).has('accountId')).toBe(
			false
		);
	});
});

describe('hasMerchantRule', () => {
	const rule = { merchantKey: 'IGA', sign: 'out' as const };
	it('finds the very rule, whatever the case, or one for any sign', () => {
		expect(hasMerchantRule([rule], 'iga', 'out')).toBe(true);
		expect(hasMerchantRule([rule], 'IGA', 'in')).toBe(false);
		expect(hasMerchantRule([{ ...rule, sign: 'any' }], 'IGA', 'in')).toBe(true);
		expect(hasMerchantRule([{ ...rule, contains: 'x' }], 'IGA', 'out')).toBe(false);
		expect(hasMerchantRule([], 'IGA', 'out')).toBe(false);
	});
});
