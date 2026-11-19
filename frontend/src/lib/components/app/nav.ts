import type { Component } from 'svelte';
import HouseIcon from '@lucide/svelte/icons/house';
import ArrowLeftRightIcon from '@lucide/svelte/icons/arrow-left-right';
import LandmarkIcon from '@lucide/svelte/icons/landmark';
import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
import type { Key } from '#lib/i18n/index.svelte.js';

type NavEntry = {
	href: '/' | '/transactions' | '/accounts' | '/more';
	/** Route id for resolve(). */
	route: '/(app)' | '/(app)/transactions' | '/(app)/accounts' | '/(app)/more';
	label: Key;
	icon: Component;
	/** Other path prefixes that belong to this entry. */
	also?: string[];
};

/** The main navigation: bottom bar on phones, sidebar on wider screens. */
export const NAV: NavEntry[] = [
	{ href: '/', route: '/(app)', label: 'nav.home', icon: HouseIcon },
	{
		href: '/transactions',
		route: '/(app)/transactions',
		label: 'nav.transactions',
		icon: ArrowLeftRightIcon
	},
	{ href: '/accounts', route: '/(app)/accounts', label: 'nav.accounts', icon: LandmarkIcon },
	{
		href: '/more',
		route: '/(app)/more',
		label: 'nav.more',
		icon: EllipsisIcon,
		also: ['/settings', '/profile']
	}
];

const under = (prefix: string, pathname: string) =>
	pathname === prefix || pathname.startsWith(prefix + '/');

/** Whether pathname belongs to the nav entry. */
export function isActive(entry: NavEntry, pathname: string): boolean {
	if (entry.href === '/') return pathname === '/';
	return [entry.href, ...(entry.also ?? [])].some((p) => under(p, pathname));
}
