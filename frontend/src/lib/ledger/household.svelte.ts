// The Households of the current User and the one picked in the header. The pick is kept per tab
// (sessionStorage), so two tabs can look at two Households.
import { goto } from '$app/navigation';
import { api } from '#lib/api/client.js';
import { session } from '#lib/session.svelte.js';
import { setZone } from '#lib/zone.js';
import type { components } from '#lib/api/schema.js';

export type Household = components['schemas']['Household'];

const STORAGE_KEY = 'budgestify-household';
/** The picker value for "no Household": the User's personal view. */
export const PERSONAL = 'personal';

class Households {
	/** The Households in use; `archived` the others, which only their own page lists. */
	list = $state<Household[]>([]);
	archived = $state<Household[]>([]);
	loaded = $state(false);
	selectedId = $state<string>(PERSONAL);

	/** The picked Household, or null for the personal view. An archived one stays pickable while its links are readable (#146). */
	get selected(): Household | null {
		const id = this.selectedId;
		return this.list.find((h) => h.id === id) ?? this.archived.find((h) => h.id === id) ?? null;
	}

	/** Fetches the Households and restores this tab's pick (falling back to personal if it is gone). */
	async load(): Promise<void> {
		// nothing of a previous load (or of another User) survives a failed one
		let list: Household[] = [];
		try {
			const { data } = await api.GET('/households');
			if (data) list = data;
		} catch {
			/* offline: the personal view only */
		}
		this.list = list.filter((h) => !h.archived);
		this.archived = list.filter((h) => h.archived);
		this.loaded = true;
		let saved: string | null = null;
		try {
			saved = sessionStorage.getItem(STORAGE_KEY);
		} catch {
			/* storage blocked */
		}
		// an alert opens on the Household it is about
		const url = new URL(location.href);
		const asked = url.searchParams.get('household');
		if (asked) {
			saved = asked;
			url.searchParams.delete('household');
			// a full goto, so page.url follows the address (#143): history.replaceState and a shallow goto
			// both leave page.url holding the Household the alert asked for
			// eslint-disable-next-line svelte/no-navigation-without-resolve -- the alert's own address, from location.href
			void goto(url.toString(), { reset: false, replace: true });
		}
		this.select(saved ?? PERSONAL);
	}

	/** Civil dates follow the picked Household, or the zone the User chose for their personal view. */
	applyZone() {
		setZone(this.selected ? this.selected.timezone : session.user?.timezone);
	}

	select(id: string) {
		const known =
			id === PERSONAL ||
			this.list.some((h) => h.id === id) ||
			this.archived.some((h) => h.id === id);
		this.selectedId = known ? id : PERSONAL;
		this.applyZone();
		try {
			sessionStorage.setItem(STORAGE_KEY, this.selectedId);
		} catch {
			/* storage blocked */
		}
	}
}

export const households = new Households();
