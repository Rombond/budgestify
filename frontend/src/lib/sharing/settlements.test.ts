import { describe, expect, it } from 'vitest';
import {
	dateWindow,
	matchCandidates,
	settlementActions,
	suggestionAction,
	type Actor,
	type Settlement,
	type Transaction
} from './settlements.js';

const parties = new Map([
	['me', { id: 'me', name: 'Me', guest: false, former: false }],
	['bob', { id: 'bob', name: 'Bob', guest: false, former: false }],
	['zoe', { id: 'zoe', name: 'Zoe', guest: true, former: false }],
	['old', { id: 'old', name: 'Old', guest: false, former: true }]
]);
const user: Actor = { me: 'me', isAdmin: false, parties };
const admin: Actor = { ...user, isAdmin: true };

const settlement = (
	from: string,
	to: string,
	status: Settlement['status'] = 'paid',
	over: Partial<Settlement> = {}
): Settlement => ({
	id: 's',
	householdId: 'h',
	fromMemberId: from,
	toMemberId: to,
	amount: { minor: '2500', currency: 'EUR' },
	date: '2026-11-10',
	status,
	createdAt: '',
	updatedAt: '',
	...over
});

describe('settlementActions', () => {
	it('lets the debtor cancel a paid one but not confirm it', () => {
		expect(settlementActions(settlement('me', 'bob'), user)).toEqual({
			cancel: true,
			confirm: false,
			reopen: false,
			match: true,
			unlink: false
		});
	});
	it('lets the creditor confirm, cancel, match a paid one and reopen a confirmed one', () => {
		expect(settlementActions(settlement('bob', 'me'), user)).toEqual({
			cancel: true,
			confirm: true,
			reopen: false,
			match: true,
			unlink: false
		});
		expect(settlementActions(settlement('bob', 'me', 'confirmed'), user)).toEqual({
			cancel: false,
			confirm: false,
			reopen: true,
			match: true,
			unlink: false
		});
	});
	it('offers nothing on a cancelled one or to a bystander', () => {
		const none = { cancel: false, confirm: false, reopen: false, match: false, unlink: false };
		expect(settlementActions(settlement('bob', 'me', 'cancelled'), user)).toEqual(none);
		expect(settlementActions(settlement('bob', 'zoe'), user)).toEqual(none);
		expect(settlementActions(settlement('bob', 'old'), user)).toEqual(none);
	});
	it('lets an admin act for a Guest or former Member, but not on the other side of their own', () => {
		expect(settlementActions(settlement('bob', 'zoe'), admin).confirm).toBe(true);
		expect(settlementActions(settlement('old', 'bob'), admin).cancel).toBe(true);
		// a party missing from the Household's people has left it
		expect(settlementActions(settlement('bob', 'ghost'), admin).confirm).toBe(true);
		expect(settlementActions(settlement('bob', 'ghost'), user).confirm).toBe(false);
		// a Member who is neither Guest nor former is not proxied
		expect(settlementActions(settlement('zoe', 'bob'), admin).confirm).toBe(false);
		// the admin is the debtor: they cannot confirm their own payment to a Guest
		expect(settlementActions(settlement('me', 'zoe'), admin).confirm).toBe(false);
		// a Guest never proxies match: only the creditor's own Transactions qualify
		expect(settlementActions(settlement('bob', 'zoe'), admin).match).toBe(false);
	});
	it('lets each side take its own linked line back, and only that one', () => {
		// the debtor linked their outflow: they can take it back
		expect(
			settlementActions(settlement('me', 'bob', 'paid', { paidTransactionId: 't-out' }), user)
				.unlink
		).toBe(true);
		// the creditor linked their inflow: they can take it back
		expect(
			settlementActions(settlement('bob', 'me', 'confirmed', { transactionId: 't-in' }), user)
				.unlink
		).toBe(true);
		// the link on the other side is not mine to take
		expect(
			settlementActions(settlement('bob', 'me', 'paid', { paidTransactionId: 't-out' }), user)
				.unlink
		).toBe(false);
		expect(
			settlementActions(settlement('me', 'bob', 'confirmed', { transactionId: 't-in' }), user)
				.unlink
		).toBe(false);
		// nor is a link between two others, even for an admin
		expect(
			settlementActions(settlement('bob', 'zoe', 'confirmed', { transactionId: 't-in' }), admin)
				.unlink
		).toBe(false);
		// a cancelled Settlement keeps no link
		expect(
			settlementActions(settlement('bob', 'me', 'cancelled', { transactionId: 't-in' }), user)
				.unlink
		).toBe(false);
	});
});

describe('suggestionAction', () => {
	it('pays what I owe, forgives what I am owed, and leaves the rest', () => {
		expect(suggestionAction('me', 'bob', user)).toBe('pay');
		expect(suggestionAction('bob', 'me', user)).toBe('forgive');
		expect(suggestionAction('bob', 'zoe', user)).toBeNull();
		expect(suggestionAction('zoe', 'bob', user)).toBeNull();
	});
	it('lets an admin record what a Guest or former Member owes', () => {
		expect(suggestionAction('zoe', 'bob', admin)).toBe('pay');
		expect(suggestionAction('old', 'bob', admin)).toBe('pay');
		expect(suggestionAction('bob', 'zoe', admin)).toBeNull();
	});
});

const tx = (over: Partial<Transaction>): Transaction => ({
	id: 't1',
	accountId: 'acc',
	amount: { minor: '2500', currency: 'EUR' },
	date: '2026-11-12',
	description: '',
	shared: false,
	ownerUserId: 'me',
	note: '',
	tags: [],
	createdAt: '',
	updatedAt: '',
	...over
});

describe('matchCandidates', () => {
	const s = settlement('bob', 'me');
	it('keeps my own unshared inflow of the exact amount within 5 days', () => {
		expect(matchCandidates(s, [tx({})], 'me', new Set())).toHaveLength(1);
		expect(matchCandidates(s, [tx({ date: '2026-11-15' })], 'me', new Set())).toHaveLength(1);
		expect(matchCandidates(s, [tx({ date: '2026-11-05' })], 'me', new Set())).toHaveLength(1);
	});
	it('keeps an incoming Transfer leg and a line of this Household', () => {
		expect(matchCandidates(s, [tx({ transferId: 'x' })], 'me', new Set())).toHaveLength(1);
		expect(matchCandidates(s, [tx({ householdId: 'h' })], 'me', new Set())).toHaveLength(1);
	});
	it('drops what cannot prove it', () => {
		const cases: Partial<Transaction>[] = [
			{ date: '2026-11-16' },
			{ date: '2026-11-04' },
			{ shared: true },
			{ ownerUserId: 'bob' },
			{ amount: { minor: '2499', currency: 'EUR' } },
			{ amount: { minor: '-2500', currency: 'EUR' } },
			{ amount: { minor: '2500', currency: 'USD' } },
			{ householdId: 'other' }
		];
		for (const c of cases)
			expect(matchCandidates(s, [tx(c)], 'me', new Set()), JSON.stringify(c)).toEqual([]);
		expect(matchCandidates(s, [tx({})], 'me', new Set(['t1']))).toEqual([]);
	});
});

describe('matchCandidates for the debtor', () => {
	const s = settlement('me', 'bob'); // I owe Bob, so my payment is an outflow
	it('keeps my own outflow of the exact amount within 5 days', () => {
		const out = tx({ amount: { minor: '-2500', currency: 'EUR' } });
		expect(matchCandidates(s, [out], 'me', new Set())).toHaveLength(1);
		expect(
			matchCandidates(
				s,
				[tx({ amount: { minor: '-2500', currency: 'EUR' }, date: '2026-11-15' })],
				'me',
				new Set()
			)
		).toHaveLength(1);
		// a Transfer leg out and a line of this Household count too
		expect(
			matchCandidates(
				s,
				[tx({ amount: { minor: '-2500', currency: 'EUR' }, transferId: 'x' })],
				'me',
				new Set()
			)
		).toHaveLength(1);
		expect(
			matchCandidates(
				s,
				[tx({ amount: { minor: '-2500', currency: 'EUR' }, householdId: 'h' })],
				'me',
				new Set()
			)
		).toHaveLength(1);
	});
	it('drops an inflow, a wrong amount, another currency and a date too far', () => {
		const cases: Partial<Transaction>[] = [
			{ amount: { minor: '2500', currency: 'EUR' } }, // an inflow proves nothing for the debtor
			{ amount: { minor: '-2499', currency: 'EUR' } },
			{ amount: { minor: '-2500', currency: 'USD' } },
			{ date: '2026-11-16' },
			{ date: '2026-11-04' },
			{ shared: true },
			{ ownerUserId: 'bob' }
		];
		for (const c of cases)
			expect(matchCandidates(s, [tx(c)], 'me', new Set()), JSON.stringify(c)).toEqual([]);
		expect(
			matchCandidates(
				s,
				[tx({ amount: { minor: '-2500', currency: 'EUR' } })],
				'me',
				new Set(['t1'])
			),
			't1 is already linked'
		).toEqual([]);
	});
});

describe('dateWindow', () => {
	it('spans the days around a date, across months and years', () => {
		expect(dateWindow('2026-11-10', 5)).toEqual({ from: '2026-11-05', to: '2026-11-15' });
		expect(dateWindow('2026-01-02', 5)).toEqual({ from: '2025-12-28', to: '2026-01-07' });
	});
});
