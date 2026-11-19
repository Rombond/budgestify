import { describe, expect, it } from 'vitest';
import {
	allDecided,
	canSync,
	candidateAccounts,
	initialChoice,
	linkedAccountIds,
	mappableAccounts,
	toMappings,
	undecidedCount,
	type BankAccount,
	type BankConnection,
	type Choice
} from './mapping.js';
import type { Account } from '#lib/ledger/data.js';

const ba = (o: Partial<BankAccount> & { externalId: string }): BankAccount => ({
	name: 'Chequing',
	type: 'depository',
	ignored: false,
	currency: 'CAD',
	mask: '1234',
	...o
});
const acc = (o: Partial<Account> & { id: string }) =>
	({ name: o.id, currency: 'CAD', archived: false, ...o }) as Account;

describe('mappableAccounts', () => {
	const list = [
		acc({ id: 'mine', ownerUserId: 'u1' }),
		acc({ id: 'theirs', ownerUserId: 'u2' }),
		acc({ id: 'joint-admin', householdId: 'h1' }),
		acc({ id: 'joint-member', householdId: 'h2' }),
		acc({ id: 'arch', ownerUserId: 'u1', archived: true }),
		acc({ id: 'taken', ownerUserId: 'u1' })
	];
	it('keeps own, admin-joint, unarchived, unlinked accounts', () => {
		expect(
			mappableAccounts(list, 'u1', new Set(['h1']), new Set(['taken'])).map((a) => a.id)
		).toEqual(['mine', 'joint-admin']);
	});
});

describe('linkedAccountIds', () => {
	it('collects the mappings of the other connections', () => {
		const c = (id: string, accountId?: string) =>
			({ id, accounts: [ba({ externalId: id, accountId })] }) as BankConnection;
		expect([...linkedAccountIds([c('a', 'x'), c('b', 'y'), c('c')], 'b')]).toEqual(['x']);
	});
});

describe('candidateAccounts', () => {
	it('keeps same-currency, unarchived accounts', () => {
		const list = [
			acc({ id: 'a' }),
			acc({ id: 'b', currency: 'EUR' }),
			acc({ id: 'c', archived: true })
		];
		expect(candidateAccounts(ba({ externalId: 'x' }), list).map((a) => a.id)).toEqual(['a']);
	});
	it('offers none when the bank gives no currency', () => {
		expect(
			candidateAccounts(ba({ externalId: 'x', currency: undefined }), [acc({ id: 'a' })])
		).toEqual([]);
	});
});

describe('initialChoice', () => {
	it('reads the server state', () => {
		expect(initialChoice(ba({ externalId: 'x', accountId: 'a' }), [acc({ id: 'a' })])).toEqual({
			kind: 'existing',
			accountId: 'a'
		});
		expect(initialChoice(ba({ externalId: 'x', accountId: 'a' }), [])).toEqual({ kind: 'unset' });
		expect(initialChoice(ba({ externalId: 'x', ignored: true }), [])).toEqual({ kind: 'ignore' });
		expect(initialChoice(ba({ externalId: 'x' }), [])).toEqual({ kind: 'unset' });
		expect(initialChoice(ba({ externalId: 'x', currency: undefined }), [])).toEqual({
			kind: 'ignore'
		});
	});
});

describe('toMappings', () => {
	const accounts = [
		ba({ externalId: '1' }),
		ba({ externalId: '2' }),
		ba({ externalId: '3' }),
		ba({ externalId: '4' })
	];
	it('builds one mapping per decided account', () => {
		const choices: Record<string, Choice> = {
			'1': { kind: 'existing', accountId: 'acc1' },
			'2': { kind: 'new', name: 'Chequing ··1234' },
			'3': { kind: 'new', name: ' Mine ' },
			'4': { kind: 'unset' }
		};
		expect(toMappings(choices, accounts)).toEqual([
			{ externalId: '1', accountId: 'acc1' },
			{ externalId: '2', newAccount: {} },
			{ externalId: '3', newAccount: { name: 'Mine' } }
		]);
	});
	it('sends ignore', () => {
		expect(toMappings({ '1': { kind: 'ignore' } }, accounts)).toEqual([
			{ externalId: '1', ignore: true }
		]);
	});
});

describe('allDecided / canSync', () => {
	const accounts = [ba({ externalId: '1' }), ba({ externalId: '2' })];
	it('needs every account decided', () => {
		expect(allDecided({ '1': { kind: 'ignore' } }, accounts)).toBe(false);
		expect(
			allDecided({ '1': { kind: 'ignore' }, '2': { kind: 'existing', accountId: '' } }, accounts)
		).toBe(false);
		expect(allDecided({ '1': { kind: 'ignore' }, '2': { kind: 'new', name: '' } }, accounts)).toBe(
			true
		);
	});
	const conn = (accounts: BankAccount[]) => ({ accounts }) as BankConnection;
	it('syncs only when nothing is undecided and something is mapped', () => {
		expect(undecidedCount(conn(accounts))).toBe(2);
		expect(
			canSync(
				conn([ba({ externalId: '1', accountId: 'a' }), ba({ externalId: '2', ignored: true })])
			)
		).toBe(true);
		expect(canSync(conn([ba({ externalId: '1', accountId: 'a' }), ba({ externalId: '2' })]))).toBe(
			false
		);
		expect(canSync(conn([ba({ externalId: '1', ignored: true })]))).toBe(false);
	});
});
