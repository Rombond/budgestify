import { describe, expect, it } from 'vitest';
import {
	acceptSelection,
	chunk,
	keysAtLeast,
	sortByCount,
	chosenCategory,
	groupKey,
	groupRule,
	runGroup,
	signOf,
	similarLines,
	splitGroups,
	type SuggestionGroup
} from './review.js';

function group(over: Partial<SuggestionGroup> & { merchantKey: string }): SuggestionGroup {
	return {
		merchant: over.merchantKey,
		sign: 'out',
		count: 1,
		totals: [],
		from: '2026-11-01',
		to: '2026-11-02',
		samples: [],
		alternatives: [],
		possibleTransfer: false,
		ignored: false,
		...over
	};
}

const suggest = (categoryId: string, confidence: number) => ({
	categoryId,
	confidence,
	source: 'learned' as const,
	reason: 'merchant_history' as const
});

describe('Accept selection', () => {
	const groups = [
		group({ merchantKey: 'IGA', count: 5, suggestion: suggest('groceries', 80) }),
		group({ merchantKey: 'CAFE', count: 3, suggestion: suggest('coffee', 60) }),
		group({ merchantKey: 'SALARY', count: 2 }),
		group({
			merchantKey: 'VIREMENT',
			count: 4,
			possibleTransfer: true,
			suggestion: suggest('x', 99)
		}),
		group({ merchantKey: 'HYDRO', count: 7, suggestion: suggest('utilities', 95) })
	];
	const keys = (...ms: string[]) => new Set(ms.map((m) => groupKey(group({ merchantKey: m }))));

	it('helper picks the groups at or above a level, never a possible transfer', () => {
		const at = (n: number) => keysAtLeast(groups, n).length;
		expect([at(60), at(70), at(80), at(90), at(100)]).toEqual([3, 2, 2, 1, 0]);
	});

	it('takes the selected groups at any confidence, with the picked category', () => {
		const list = acceptSelection(
			groups,
			{ [groupKey(groups[4])]: 'dining' },
			keys('CAFE', 'HYDRO')
		);
		expect(list.map((a) => [a.group.merchantKey, a.categoryId])).toEqual([
			['CAFE', 'coffee'],
			['HYDRO', 'dining']
		]);
	});

	it('leaves out a selected group with no category, takes one with a pick', () => {
		const none = group({ merchantKey: 'X' });
		expect(acceptSelection([none], {}, keys('X'))).toEqual([]);
		expect(acceptSelection([none], { [groupKey(none)]: 'c' }, keys('X'))).toHaveLength(1);
	});

	it('sorts by line count, biggest first', () => {
		expect(sortByCount(groups).map((g) => g.merchantKey)).toEqual([
			'HYDRO',
			'IGA',
			'VIREMENT',
			'CAFE',
			'SALARY'
		]);
	});

	it('is cut in requests of at most 100 groups', () => {
		expect(chunk([1, 2, 3, 4, 5], 2)).toEqual([[1, 2], [3, 4], [5]]);
		expect(chunk([], 100)).toEqual([]);
		expect(
			chunk(
				Array.from({ length: 250 }, (_, i) => i),
				100
			).map((c) => c.length)
		).toEqual([100, 100, 50]);
	});

	it('shows possible transfers apart', () => {
		const { review, transfers } = splitGroups(groups);
		expect(transfers.map((g) => g.merchantKey)).toEqual(['VIREMENT']);
		expect(review).toHaveLength(4);
	});
});

describe('picking a category', () => {
	const g = group({ merchantKey: 'IGA', suggestion: suggest('groceries', 90) });
	it('prefers the User over the suggestion, and may have none', () => {
		expect(chosenCategory(g, {})).toBe('groceries');
		expect(chosenCategory(g, { [groupKey(g)]: 'dining' })).toBe('dining');
		expect(chosenCategory(group({ merchantKey: 'X' }), {})).toBe('');
		// emptied on purpose: no category, and the group is out of Accept selection
		expect(chosenCategory(g, { [groupKey(g)]: '' })).toBe('');
		expect(acceptSelection([g], { [groupKey(g)]: '' }, new Set([groupKey(g)]))).toEqual([]);
	});
	it('keeps the category set in the key', () => {
		expect(groupKey(g)).not.toBe(groupKey({ ...g, householdId: 'h1' }));
		expect(groupKey({ ...g, sign: 'in' })).not.toBe(groupKey(g));
		expect(runGroup(g, 'c1')).toEqual({ merchantKey: 'IGA', sign: 'out', categoryId: 'c1' });
	});
});

describe('sign', () => {
	it('names spending out and income in', () => {
		expect(signOf({ minor: '-1' })).toBe('out');
		expect(signOf({ minor: '250' })).toBe('in');
	});
});

describe('similar lines', () => {
	const line = { id: 'l1', amount: { minor: '-500', currency: 'CAD' } };
	const other = (id: string, minor: string, householdId?: string) => ({
		id,
		householdId,
		amount: { minor }
	});
	it('same sign and category set, the line itself left out', () => {
		const lines = [
			other('l1', '-500'),
			other('l2', '-700'),
			other('l3', '300'),
			other('l4', '-100', 'h1')
		];
		expect(similarLines(lines, line).map((l) => l.id)).toEqual(['l2']);
		expect(similarLines(lines, { ...line, householdId: 'h1' }).map((l) => l.id)).toEqual(['l4']);
	});
});

describe('always (a rule for the Merchant)', () => {
	it('asks the run for a rule only when ticked', () => {
		const g = group({ merchantKey: 'IGA' });
		expect(runGroup(g, 'c1')).toEqual({ merchantKey: 'IGA', sign: 'out', categoryId: 'c1' });
		expect(runGroup(g, 'c1', true)).toEqual({
			merchantKey: 'IGA',
			sign: 'out',
			categoryId: 'c1',
			createRule: true
		});
	});
	it('builds the rule of a group in the groups own set', () => {
		expect(groupRule(group({ merchantKey: 'IGA', merchant: 'Iga' }), 'c1')).toEqual({
			name: 'Iga',
			merchantKey: 'IGA',
			sign: 'out',
			categoryId: 'c1'
		});
		expect(
			groupRule(group({ merchantKey: 'IGA', merchant: 'Iga', householdId: 'h1', sign: 'in' }), 'c1')
		).toMatchObject({ householdId: 'h1', sign: 'in' });
	});
});
