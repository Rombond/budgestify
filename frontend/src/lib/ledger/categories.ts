// The category tree flattened for a picker, and the one place that decides how a category is named.
import type { components } from '#lib/api/schema.js';
import en from '../../../../locales/en/web.json';
import { t, type Key } from '#lib/i18n/index.svelte.js';

export type Category = components['schemas']['Category'];
/** What a label needs from a category. */
export type Labelled = Pick<Category, 'name' | 'nameCustom'> & { key?: string };
/** A picker entry: the category and its ancestors (root first), so labels follow the UI language live. */
export type CategoryOption = {
	id: string;
	depth: number;
	kind: Category['kind'];
	chain: Labelled[];
};

type Translate = (key: Key) => string;

/**
 * How a category is shown: a seeded category nobody renamed is translated in the current UI language
 * (`category.seed.<key>`), anything else shows its stored name. Use it wherever a category is displayed or
 * picked.
 */
export function categoryLabel(cat: Labelled, translate: Translate = t): string {
	const id = `category.seed.${cat.key}`;
	if (cat.key && !cat.nameCustom && id in en) return translate(id as Key);
	return cat.name;
}

/** The label of a picker entry. */
export function optionLabel(o: CategoryOption, translate: Translate = t): string {
	return categoryLabel(o.chain[o.chain.length - 1], translate);
}

/** The full path of a picker entry ("Food › Groceries"). */
export function optionPath(o: CategoryOption, translate: Translate = t): string {
	return o.chain.map((c) => categoryLabel(c, translate)).join(' › ');
}

/** Every category of the tree, parents before their children, with its depth and its chain of ancestors. */
export function flattenCategories(
	tree: Category[],
	depth = 0,
	parents: Labelled[] = []
): CategoryOption[] {
	return tree.flatMap((c) => {
		const chain = [...parents, c];
		return [
			{ id: c.id, depth, kind: c.kind, chain },
			...flattenCategories(c.children, depth + 1, chain)
		];
	});
}

/**
 * The label of a picker entry inside a native select: indented by depth with non-breaking spaces (a select
 * collapses ordinary ones) and a branch mark, so the hierarchy reads in the list.
 */
export function optionTreeLabel(o: CategoryOption, translate: Translate = t): string {
	if (o.depth === 0) return optionLabel(o, translate);
	return '   '.repeat(o.depth - 1) + ' └ ' + optionLabel(o, translate);
}

/** `options` with a new category put first among the subcategories of `parentId` (last of all at the top level). */
export function insertOption(
	options: CategoryOption[],
	category: Category,
	parentId: string
): CategoryOption[] {
	const at = options.findIndex((o) => o.id === parentId);
	const parent = options[at];
	const option: CategoryOption = {
		id: category.id,
		depth: parent ? parent.depth + 1 : 0,
		kind: category.kind,
		chain: [...(parent?.chain ?? []), category]
	};
	return parent
		? [...options.slice(0, at + 1), option, ...options.slice(at + 1)]
		: [...options, option];
}
