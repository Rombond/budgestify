import type { Component } from 'svelte';
import HouseIcon from '@lucide/svelte/icons/house';
import ArrowLeftRightIcon from '@lucide/svelte/icons/arrow-left-right';
import LandmarkIcon from '@lucide/svelte/icons/landmark';
import RepeatIcon from '@lucide/svelte/icons/repeat';
import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
import WorkflowIcon from '@lucide/svelte/icons/workflow';
import PiggyBankIcon from '@lucide/svelte/icons/piggy-bank';
import TrendingUpIcon from '@lucide/svelte/icons/trending-up';
import WalletIcon from '@lucide/svelte/icons/wallet';
import GaugeIcon from '@lucide/svelte/icons/gauge';
import ChartColumnIcon from '@lucide/svelte/icons/chart-column';
import UsersIcon from '@lucide/svelte/icons/users';
import ScaleIcon from '@lucide/svelte/icons/scale';
import SplitIcon from '@lucide/svelte/icons/split';
import FolderTreeIcon from '@lucide/svelte/icons/folder-tree';
import TagsIcon from '@lucide/svelte/icons/tags';
import BellIcon from '@lucide/svelte/icons/bell';
import ShieldIcon from '@lucide/svelte/icons/shield';
import UserCogIcon from '@lucide/svelte/icons/user-cog';
import ListChecksIcon from '@lucide/svelte/icons/list-checks';
import TicketIcon from '@lucide/svelte/icons/ticket';
import type { Key } from '#lib/i18n/index.svelte.js';

type NavEntry = {
	href: '/' | '/transactions' | '/accounts' | '/recurring' | '/more';
	/** Route id for resolve(). */
	route: '/(app)' | '/(app)/transactions' | '/(app)/accounts' | '/(app)/recurring' | '/(app)/more';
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
	{ href: '/recurring', route: '/(app)/recurring', label: 'nav.recurring', icon: RepeatIcon },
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

type SidebarRoute =
	| '/(app)'
	| '/(app)/transactions'
	| '/(app)/transactions/review'
	| '/(app)/accounts'
	| '/(app)/cashflow'
	| '/(app)/budget'
	| '/(app)/recurring'
	| '/(app)/more/portfolio'
	| '/(app)/more/net-worth'
	| '/(app)/more/contribution-room'
	| '/(app)/more/reports'
	| '/(app)/more/households'
	| '/(app)/more/sharing'
	| '/(app)/more/balances'
	| '/(app)/settings/connections'
	| '/(app)/settings/categories'
	| '/(app)/settings/rules'
	| '/(app)/settings/notifications'
	| '/(app)/settings/security'
	| '/(app)/settings/users'
	| '/(app)/more/invitations';

export type SidebarItem = {
	href: string;
	route: SidebarRoute;
	label: Key;
	icon: Component;
	/** Only the server Admin sees it. */
	admin?: true;
};

export type SidebarGroup = { label: Key; items: SidebarItem[] };

/** The desktop sidebar: every main destination, grouped (phones keep the five entries of NAV and "More"). */
export const SIDEBAR: SidebarGroup[] = [
	{
		label: 'nav.group.overview',
		items: [
			{ href: '/', route: '/(app)', label: 'nav.home', icon: HouseIcon },
			{
				href: '/transactions',
				route: '/(app)/transactions',
				label: 'nav.transactions',
				icon: ArrowLeftRightIcon
			},
			{
				href: '/transactions/review',
				route: '/(app)/transactions/review',
				label: 'nav.review',
				icon: ListChecksIcon
			},
			{ href: '/accounts', route: '/(app)/accounts', label: 'nav.accounts', icon: LandmarkIcon },
			{ href: '/cashflow', route: '/(app)/cashflow', label: 'nav.cashflow', icon: WorkflowIcon },
			{ href: '/budget', route: '/(app)/budget', label: 'page.more.budget', icon: PiggyBankIcon },
			{ href: '/recurring', route: '/(app)/recurring', label: 'nav.recurring', icon: RepeatIcon }
		]
	},
	{
		label: 'nav.group.wealth',
		items: [
			{
				href: '/more/portfolio',
				route: '/(app)/more/portfolio',
				label: 'portfolio.title',
				icon: TrendingUpIcon
			},
			{
				href: '/more/net-worth',
				route: '/(app)/more/net-worth',
				label: 'networth.title',
				icon: WalletIcon
			},
			{
				href: '/more/contribution-room',
				route: '/(app)/more/contribution-room',
				label: 'room.title',
				icon: GaugeIcon
			},
			{
				href: '/more/reports',
				route: '/(app)/more/reports',
				label: 'reports.title',
				icon: ChartColumnIcon
			}
		]
	},
	{
		label: 'nav.group.household',
		items: [
			{
				href: '/more/households',
				route: '/(app)/more/households',
				label: 'households.title',
				icon: UsersIcon
			},
			{
				href: '/more/sharing',
				route: '/(app)/more/sharing',
				label: 'sharing.title',
				icon: SplitIcon
			},
			{
				href: '/more/balances',
				route: '/(app)/more/balances',
				label: 'balances.title',
				icon: ScaleIcon
			}
		]
	},
	{
		label: 'nav.group.settings',
		items: [
			{
				href: '/settings/connections',
				route: '/(app)/settings/connections',
				label: 'bank.title',
				icon: LandmarkIcon
			},
			{
				href: '/settings/categories',
				route: '/(app)/settings/categories',
				label: 'categories.title',
				icon: FolderTreeIcon
			},
			{
				href: '/settings/rules',
				route: '/(app)/settings/rules',
				label: 'nav.rules',
				icon: TagsIcon
			},
			{
				href: '/settings/notifications',
				route: '/(app)/settings/notifications',
				label: 'shell.notifications',
				icon: BellIcon
			},
			{
				href: '/settings/security',
				route: '/(app)/settings/security',
				label: 'shell.security',
				icon: ShieldIcon
			},
			{
				href: '/settings/users',
				route: '/(app)/settings/users',
				label: 'users.title',
				icon: UserCogIcon,
				admin: true
			},
			{
				href: '/more/invitations',
				route: '/(app)/more/invitations',
				label: 'invitations.title',
				icon: TicketIcon,
				admin: true
			}
		]
	}
];

/** The sidebar groups a User sees: admin-only entries are left out for anyone else. */
export function sidebarFor(isAdmin: boolean): SidebarGroup[] {
	return SIDEBAR.map((g) => ({ ...g, items: g.items.filter((i) => isAdmin || !i.admin) }));
}

/** Whether pathname belongs to the sidebar item. */
export function isItemActive(item: Pick<SidebarItem, 'href'>, pathname: string): boolean {
	if (item.href === '/') return pathname === '/';
	// the review screen is under /transactions but has its own entry
	if (item.href === '/transactions' && under('/transactions/review', pathname)) return false;
	return under(item.href, pathname);
}
