import { describe, expect, it } from 'vitest';
import {
	categoryLabel,
	flattenCategories,
	optionLabel,
	optionPath,
	optionTreeLabel,
	type Category
} from './categories.js';

const cat = (over: Partial<Category>): Category => ({
	id: 'c',
	name: 'Groceries',
	nameCustom: false,
	kind: 'expense',
	children: [],
	...over
});
const tr = (key: string) => `[${key}]`;

describe('categoryLabel', () => {
	it('translates a seeded category that was never renamed', () => {
		expect(categoryLabel(cat({ key: 'groceries' }), tr)).toBe('[category.seed.groceries]');
	});
	it('shows the name of a renamed seeded category', () => {
		expect(categoryLabel(cat({ key: 'groceries', nameCustom: true, name: 'Market' }), tr)).toBe(
			'Market'
		);
	});
	it('shows the name of a category a User made', () => {
		expect(categoryLabel(cat({ name: 'Pets', nameCustom: true }), tr)).toBe('Pets');
	});
	it('falls back to the name for a seed key the catalog does not know', () => {
		expect(categoryLabel(cat({ key: 'future_key', name: 'Future' }), tr)).toBe('Future');
	});
});

describe('flattenCategories', () => {
	it('keeps the chain so labels and paths are translated on read', () => {
		const tree = [cat({ id: 'f', key: 'food', children: [cat({ id: 'g', key: 'groceries' })] })];
		const got = flattenCategories(tree);
		expect(got.map((o) => [o.id, o.depth, optionLabel(o, tr)])).toEqual([
			['f', 0, '[category.seed.food]'],
			['g', 1, '[category.seed.groceries]']
		]);
		expect(optionPath(got[1], tr)).toBe('[category.seed.food] › [category.seed.groceries]');
	});
});

describe('optionTreeLabel', () => {
	it('indents children with non-breaking spaces and a branch mark, roots stay flat', () => {
		const tree = [
			cat({
				id: 'a',
				name: 'Food',
				children: [cat({ id: 'b', name: 'Groceries', children: [cat({ id: 'c', name: 'Bulk' })] })]
			})
		];
		const got = flattenCategories(tree).map((o) => optionTreeLabel(o, (k) => k));
		expect(got).toEqual(['Food', ' └ Groceries', '    └ Bulk']);
	});
});
