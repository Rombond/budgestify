import { describe, expect, it } from 'vitest';
import {
	acceptAllGroups,
	acceptCount,
	chunk,
	chosenCategory,
	groupKey,
	groupRule,
	runGroup,
	signOf,
	similarLines,
	splitGroups,
	tickedIds,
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
		...over
	};
}

const suggest = (categoryId: string, confidence: number) => ({
	categoryId,
	confidence,
	source: 'learned' as const,
	reason: 'merchant_history' as const
});

describe('Accept all', () => {
	const groups = [
		group({ merchantKey: 'IGA', count: 5, suggestion: suggest('groceries', 80) }),
		group({ merchantKey: 'CAFE', count: 3, suggestion: suggest('coffee', 79) }),
		group({ merchantKey: 'SALARY', count: 2 }),
		group({
			merchantKey: 'VIREMENT',
			count: 4,
			possibleTransfer: true,
			suggestion: suggest('x', 99)
		}),
		group({ merchantKey: 'HYDRO', count: 7, suggestion: suggest('utilities', 95) })
	];

	it('takes groups at or above the threshold, never a possible transfer', () => {
		const list = acceptAllGroups(groups, {}, new Set());
		expect(list.map((a) => a.group.merchantKey)).toEqual(['IGA', 'HYDRO']);
		expect(acceptCount(list)).toEqual({ groups: 2, lines: 12 });
		expect(acceptCount(acceptAllGroups(groups, {}, new Set(), 70))).toEqual({
			groups: 3,
			lines: 15
		});
		expect(acceptAllGroups(groups, {}, new Set(), 100)).toEqual([]);
	});

	it('leaves skipped groups out and uses the category the User picked', () => {
		const iga = groups[0];
		const list = acceptAllGroups(
			groups,
			{ [groupKey(groups[4])]: 'dining' },
			new Set([groupKey(iga)])
		);
		expect(list.map((a) => [a.group.merchantKey, a.categoryId])).toEqual([['HYDRO', 'dining']]);
		expect(acceptCount(list)).toEqual({ groups: 1, lines: 7 });
	});

	it('cannot accept a group with no category', () => {
		const none = group({ merchantKey: 'X', suggestion: suggest('', 90) });
		expect(acceptAllGroups([none], {}, new Set())).toEqual([]);
		expect(acceptAllGroups([none], { [groupKey(none)]: 'c' }, new Set())).toHaveLength(1);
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
		// emptied on purpose: no category, and the group is out of Accept all
		expect(chosenCategory(g, { [groupKey(g)]: '' })).toBe('');
		expect(acceptAllGroups([g], { [groupKey(g)]: '' }, new Set())).toEqual([]);
	});
	it('keeps the category set in the key', () => {
		expect(groupKey(g)).not.toBe(groupKey({ ...g, householdId: 'h1' }));
		expect(groupKey({ ...g, sign: 'in' })).not.toBe(groupKey(g));
		expect(runGroup(g, 'c1')).toEqual({ merchantKey: 'IGA', sign: 'out', categoryId: 'c1' });
	});
});

describe('ticked lines of an expanded group', () => {
	it('is null when nothing was unticked, else the ticked ids', () => {
		expect(tickedIds(['a', 'b'], new Set())).toBeNull();
		expect(tickedIds(['a', 'b', 'c'], new Set(['b']))).toEqual(['a', 'c']);
		expect(tickedIds(['a'], new Set(['a']))).toEqual([]);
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
