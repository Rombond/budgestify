import { describe, expect, it } from 'vitest';
import { isItemActive, NAV, SIDEBAR, sidebarFor } from './nav.js';

const hrefs = (isAdmin: boolean) => sidebarFor(isAdmin).flatMap((g) => g.items.map((i) => i.href));

describe('sidebar', () => {
	it('lists every main destination', () => {
		expect(hrefs(false)).toEqual(
			expect.arrayContaining([
				'/',
				'/transactions',
				'/transactions/review',
				'/accounts',
				'/cashflow',
				'/budget',
				'/recurring',
				'/more/portfolio',
				'/more/net-worth',
				'/more/contribution-room',
				'/more/reports',
				'/more/households',
				'/more/sharing',
				'/more/balances',
				'/settings/connections',
				'/settings/categories',
				'/settings/rules',
				'/settings/notifications',
				'/settings/security'
			])
		);
	});

	it('shows the users page to an Admin only', () => {
		for (const href of ['/settings/users', '/more/invitations']) {
			expect(hrefs(false)).not.toContain(href);
			expect(hrefs(true)).toContain(href);
		}
	});

	it('has no duplicate destination', () => {
		const all = SIDEBAR.flatMap((g) => g.items.map((i) => i.href));
		expect(new Set(all).size).toBe(all.length);
	});

	it('keeps the phone bar at five entries', () => {
		expect(NAV).toHaveLength(5);
	});

	it('marks an item active on its own pages only', () => {
		expect(isItemActive({ href: '/' }, '/')).toBe(true);
		expect(isItemActive({ href: '/' }, '/accounts')).toBe(false);
		expect(isItemActive({ href: '/accounts' }, '/accounts/abc')).toBe(true);
		expect(isItemActive({ href: '/more/sharing' }, '/more/balances')).toBe(false);
	});
});

describe('review entry', () => {
	it('is active on its own page, not on Transactions', () => {
		expect(isItemActive({ href: '/transactions/review' }, '/transactions/review')).toBe(true);
		expect(isItemActive({ href: '/transactions' }, '/transactions/review')).toBe(false);
		expect(isItemActive({ href: '/transactions' }, '/transactions/abc')).toBe(true);
	});
});
