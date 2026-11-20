import { describe, expect, it } from 'vitest';
import type { Account } from './data.js';
import { groupAccounts } from './groups.js';

const acc = (
	id: string,
	type: Account['type'],
	minor: string,
	currency = 'CAD',
	archived = false
) =>
	({
		id,
		type,
		currency,
		archived,
		balance: { minor, currency },
		openingBalance: { minor: '0', currency }
	}) as Account;

describe('groupAccounts', () => {
	it('groups by kind, in a fixed order, and drops empty groups', () => {
		const g = groupAccounts([
			acc('i', 'investment', '500'),
			acc('c', 'checking', '100'),
			acc('v', 'credit_card', '-30'),
			acc('s', 'savings', '200')
		]);
		expect(g.map((x) => x.key)).toEqual(['cash', 'debt', 'investment']);
		expect(g[0].accounts.map((a) => a.id)).toEqual(['c', 's']);
		expect(groupAccounts([acc('c', 'cash', '1')]).map((x) => x.key)).toEqual(['cash']);
	});

	it('totals per currency and ignores archived Accounts', () => {
		const [cash] = groupAccounts([
			acc('a', 'checking', '100'),
			acc('b', 'checking', '250', 'CAD'),
			acc('c', 'savings', '70', 'EUR'),
			acc('d', 'checking', '9999', 'CAD', true)
		]);
		expect(cash.totals).toEqual([
			{ currency: 'CAD', minor: 350n },
			{ currency: 'EUR', minor: 70n }
		]);
		expect(cash.accounts).toHaveLength(4);
	});
});
