// The category tree flattened for a picker.
import type { components } from '#lib/api/schema.js';

export type Category = components['schemas']['Category'];
export type CategoryOption = { id: string; name: string; depth: number; path: string };

/** Every category of the tree, parents before their children, with its depth and full path ("Food › Groceries"). */
export function flattenCategories(tree: Category[], depth = 0, parent = ''): CategoryOption[] {
	return tree.flatMap((c) => {
		const path = parent ? `${parent} › ${c.name}` : c.name;
		return [
			{ id: c.id, name: c.name, depth, path },
			...flattenCategories(c.children, depth + 1, path)
		];
	});
}
