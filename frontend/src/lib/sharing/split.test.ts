import { describe, expect, it } from 'vitest';
import {
	buildRule,
	draftOf,
	emptyDraft,
	namedIds,
	parsePercent,
	percentText,
	ruleOfStored,
	withoutFormer
} from './split.js';

const ctx = { participants: ['a', 'b', 'c'], allowSubset: true, decimal: '.' as const };

describe('parsePercent', () => {
	it('reads up to two decimals as basis points', () => {
		expect(parsePercent('50')).toBe(5000);
		expect(parsePercent('33.33')).toBe(3333);
		expect(parsePercent('33,3')).toBe(3330);
		expect(parsePercent('100')).toBe(10000);
		expect(parsePercent('0')).toBe(0);
	});
	it('refuses what is not a percentage', () => {
		for (const bad of ['', 'abc', '101', '100.01', '1.234', '-5', '5%'])
			expect(parsePercent(bad), bad).toBeNull();
	});
});

describe('percentText', () => {
	it('is the inverse of parsePercent', () => {
		expect(percentText(3333, '.')).toBe('33.33');
		expect(percentText(3330, ',')).toBe('33,3');
		expect(percentText(5000, '.')).toBe('50');
		expect(percentText(5, '.')).toBe('0.05');
	});
});

describe('buildRule', () => {
	it('names nobody when everyone shares equally', () => {
		const r = buildRule(emptyDraft(ctx.participants), ctx);
		expect(r).toEqual({ ok: true, rule: { kind: 'equal' } });
	});
	it('names the chosen Members only when it may', () => {
		const draft = { ...emptyDraft(ctx.participants), selected: ['a', 'c'] };
		expect(buildRule(draft, ctx)).toEqual({
			ok: true,
			rule: { kind: 'equal', memberIds: ['a', 'c'] }
		});
		expect(buildRule(draft, { ...ctx, allowSubset: false })).toEqual({
			ok: true,
			rule: { kind: 'equal' }
		});
	});
	it('needs at least one Member', () => {
		expect(buildRule({ ...emptyDraft(ctx.participants), selected: [] }, ctx)).toEqual({
			ok: false,
			error: 'split.error.noMembers'
		});
	});
	it('drops a former Member the rule still names (the server refuses them)', () => {
		const draft = {
			...emptyDraft(ctx.participants),
			kind: 'income_proportional' as const,
			selected: ['a', 'gone']
		};
		expect(buildRule(draft, ctx)).toEqual({
			ok: true,
			rule: { kind: 'income_proportional', memberIds: ['a'] }
		});
		expect(buildRule({ ...draft, selected: ['gone'] }, ctx)).toEqual({
			ok: false,
			error: 'split.error.noMembers'
		});
	});
	it('fixed shares must add up to 100 %', () => {
		const base = { ...emptyDraft(ctx.participants), kind: 'fixed_shares' as const };
		const ok = buildRule({ ...base, percents: { a: '60', b: '40' } }, ctx);
		expect(ok).toEqual({
			ok: true,
			rule: {
				kind: 'fixed_shares',
				shares: [
					{ memberId: 'a', basisPoints: 6000 },
					{ memberId: 'b', basisPoints: 4000 }
				]
			}
		});
		expect(
			buildRule({ ...base, selected: ['a', 'b'], percents: { a: '60', b: '30' } }, ctx)
		).toEqual({
			ok: false,
			error: 'split.error.percentSum'
		});
		expect(
			buildRule({ ...base, selected: ['a', 'b'], percents: { a: '60', b: 'x' } }, ctx)
		).toEqual({
			ok: false,
			error: 'split.error.percent'
		});
	});
	it('exact amounts must add up to the line, in integer minor units', () => {
		const base = {
			...emptyDraft(ctx.participants),
			kind: 'exact_amounts' as const,
			selected: ['a', 'b']
		};
		const line = { ...ctx, currency: 'EUR', total: 1000n };
		const ok = buildRule({ ...base, amounts: { a: '3.33', b: '6.67' } }, line);
		expect(ok).toEqual({
			ok: true,
			rule: {
				kind: 'exact_amounts',
				shares: [
					{ memberId: 'a', amount: { minor: '333', currency: 'EUR' } },
					{ memberId: 'b', amount: { minor: '667', currency: 'EUR' } }
				]
			}
		});
		expect(buildRule({ ...base, amounts: { a: '3.33', b: '6.66' } }, line)).toEqual({
			ok: false,
			error: 'split.error.amountSum'
		});
		expect(buildRule({ ...base, amounts: { a: '3.333', b: '6.67' } }, line)).toEqual({
			ok: false,
			error: 'split.error.amount'
		});
		expect(buildRule({ ...base, amounts: { a: '10' } }, ctx)).toEqual({
			ok: false,
			error: 'split.error.exactLine'
		});
	});
});

describe('draftOf', () => {
	it('is equal across everyone without a rule', () => {
		expect(draftOf(null, ['a', 'b'])).toEqual(emptyDraft(['a', 'b']));
	});
	it('round-trips fixed shares and subsets', () => {
		const rule = {
			kind: 'fixed_shares' as const,
			shares: [
				{ memberId: 'a', basisPoints: 3333 },
				{ memberId: 'b', basisPoints: 6667 }
			]
		};
		const d = draftOf(rule, ['a', 'b', 'c'], ',');
		expect(d.selected).toEqual(['a', 'b']);
		expect(d.percents).toEqual({ a: '33,33', b: '66,67' });
		expect(draftOf({ kind: 'equal', memberIds: ['b'] }, ['a', 'b']).selected).toEqual(['b']);
	});
});

describe('stored rules', () => {
	it('reads the History snapshot into the API shape', () => {
		const rule = ruleOfStored({
			v: 1,
			kind: 'exact_amounts',
			shares: [
				{ member: 'a', minor: 500, currency: 'EUR' },
				{ member: 'b', bp: 10 }
			]
		});
		expect(rule).toEqual({
			kind: 'exact_amounts',
			shares: [
				{ memberId: 'a', amount: { minor: '500', currency: 'EUR' } },
				{ memberId: 'b', basisPoints: 10 }
			]
		});
		expect(namedIds(rule)).toEqual(['a', 'b']);
	});
	it('refuses what is not a rule', () => {
		expect(ruleOfStored(null)).toBeNull();
		expect(ruleOfStored({ kind: 'nope' })).toBeNull();
	});
});

describe('withoutFormer', () => {
	const current = ['a', 'b'];
	it('keeps a rule that names current people only', () => {
		const rule = { kind: 'equal' as const, memberIds: ['a'] };
		expect(withoutFormer(rule, current)).toBe(rule);
	});
	it('drops a former Member from a subset', () => {
		expect(withoutFormer({ kind: 'equal', memberIds: ['a', 'gone'] }, current)).toEqual({
			kind: 'equal',
			memberIds: ['a']
		});
	});
	it('gives up when nobody is left or shares would stop adding up', () => {
		expect(withoutFormer({ kind: 'equal', memberIds: ['gone'] }, current)).toBeNull();
		const shares = [
			{ memberId: 'a', basisPoints: 5000 },
			{ memberId: 'gone', basisPoints: 5000 }
		];
		expect(withoutFormer({ kind: 'fixed_shares', shares }, current)).toBeNull();
	});
});
