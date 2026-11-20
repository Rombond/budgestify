// The icons and colours an Account may take (the API's AccountIcon list), so a line shows where it comes from.
import type { Component } from 'svelte';
import type { components } from '#lib/api/schema.js';
import LandmarkIcon from '@lucide/svelte/icons/landmark';
import PiggyBankIcon from '@lucide/svelte/icons/piggy-bank';
import CreditCardIcon from '@lucide/svelte/icons/credit-card';
import HandCoinsIcon from '@lucide/svelte/icons/hand-coins';
import BanknoteIcon from '@lucide/svelte/icons/banknote';
import TrendingUpIcon from '@lucide/svelte/icons/trending-up';
import WalletIcon from '@lucide/svelte/icons/wallet';
import CircleDollarSignIcon from '@lucide/svelte/icons/circle-dollar-sign';
import BriefcaseIcon from '@lucide/svelte/icons/briefcase';
import HouseIcon from '@lucide/svelte/icons/house';
import CarIcon from '@lucide/svelte/icons/car';
import ShoppingCartIcon from '@lucide/svelte/icons/shopping-cart';
import GraduationCapIcon from '@lucide/svelte/icons/graduation-cap';
import PlaneIcon from '@lucide/svelte/icons/plane';
import HeartIcon from '@lucide/svelte/icons/heart';
import GiftIcon from '@lucide/svelte/icons/gift';
import CoinsIcon from '@lucide/svelte/icons/coins';
import BitcoinIcon from '@lucide/svelte/icons/bitcoin';
import BuildingIcon from '@lucide/svelte/icons/building';
import StoreIcon from '@lucide/svelte/icons/store';

export type AccountIconName = components['schemas']['AccountIcon'];

/** Every icon an Account may take, in the order the picker offers them. */
export const ACCOUNT_ICONS: Record<AccountIconName, Component> = {
	landmark: LandmarkIcon,
	'piggy-bank': PiggyBankIcon,
	'credit-card': CreditCardIcon,
	'hand-coins': HandCoinsIcon,
	banknote: BanknoteIcon,
	'trending-up': TrendingUpIcon,
	wallet: WalletIcon,
	'circle-dollar-sign': CircleDollarSignIcon,
	briefcase: BriefcaseIcon,
	house: HouseIcon,
	car: CarIcon,
	'shopping-cart': ShoppingCartIcon,
	'graduation-cap': GraduationCapIcon,
	plane: PlaneIcon,
	heart: HeartIcon,
	gift: GiftIcon,
	coins: CoinsIcon,
	bitcoin: BitcoinIcon,
	building: BuildingIcon,
	store: StoreIcon
};

export const ACCOUNT_ICON_NAMES = Object.keys(ACCOUNT_ICONS) as AccountIconName[];

/** The colours the picker offers (any `#rrggbb` is accepted by the API). */
export const ACCOUNT_COLORS = [
	{ hex: '#3b82f6', name: 'blue' },
	{ hex: '#10b981', name: 'green' },
	{ hex: '#f97316', name: 'orange' },
	{ hex: '#ef4444', name: 'red' },
	{ hex: '#eab308', name: 'yellow' },
	{ hex: '#8b5cf6', name: 'purple' },
	{ hex: '#14b8a6', name: 'teal' },
	{ hex: '#ec4899', name: 'pink' },
	{ hex: '#64748b', name: 'slate' },
	{ hex: '#78716c', name: 'stone' }
] as const;

/** The icon component of an Account, falling back to the bank icon for a name this client does not know. */
export function accountIcon(name: string | undefined): Component {
	return ACCOUNT_ICONS[name as AccountIconName] ?? LandmarkIcon;
}

/** Black or white, whichever reads better on a `#rrggbb` background. */
export function onColor(hex: string): '#000000' | '#ffffff' {
	const n = parseInt(hex.slice(1), 16);
	if (!/^#[0-9a-fA-F]{6}$/.test(hex)) return '#ffffff';
	const [r, g, b] = [(n >> 16) & 255, (n >> 8) & 255, n & 255];
	return (r * 299 + g * 587 + b * 114) / 1000 > 150 ? '#000000' : '#ffffff';
}

/** What the server gives an Account of this type that has no colour or icon of its own (mirrors the API). */
export const DEFAULT_APPEARANCE: Record<
	components['schemas']['AccountType'],
	{ color: string; icon: AccountIconName }
> = {
	checking: { color: '#3b82f6', icon: 'landmark' },
	savings: { color: '#10b981', icon: 'piggy-bank' },
	credit_card: { color: '#f97316', icon: 'credit-card' },
	loan: { color: '#ef4444', icon: 'hand-coins' },
	line_of_credit: { color: '#eab308', icon: 'banknote' },
	investment: { color: '#8b5cf6', icon: 'trending-up' },
	cash: { color: '#14b8a6', icon: 'wallet' },
	other: { color: '#64748b', icon: 'circle-dollar-sign' }
};
