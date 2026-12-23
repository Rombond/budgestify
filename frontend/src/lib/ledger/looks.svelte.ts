// The looks of every category the User may meet (their own and their Households'), loaded once for the session:
// any screen can then draw a category from its id alone.
import { api } from '#lib/api/client.js';
import { categoryLooks, NO_CATEGORY, type CategoryLook } from './category-look.js';
import { households } from './household.svelte.js';
import { request } from './request.js';

class Looks {
	#byId = $state.raw(new Map<string, CategoryLook>());
	#seq = 0;

	/** Reads the category trees again: at the start, and after a category is added, renamed or moved. */
	async load(): Promise<void> {
		const mine = ++this.#seq;
		const scopes = [{}, ...households.list.map((h) => ({ householdId: h.id }))];
		const trees = await Promise.all(
			scopes.map((query) => request(api.GET('/categories', { params: { query } })))
		);
		if (mine !== this.#seq) return;
		// a tree that fails to load only costs its icons
		const out = new Map<string, CategoryLook>();
		for (const res of trees) if (res.ok) categoryLooks(res.data, out);
		this.#byId = out;
	}

	of(categoryId: string | undefined | null): CategoryLook {
		return (categoryId && this.#byId.get(categoryId)) || NO_CATEGORY;
	}
}

export const looks = new Looks();
