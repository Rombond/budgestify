import type { Account } from './data.js';
import { minorOf } from './money.js';

export type AccountGroupKey = 'cash' | 'debt' | 'investment';

export type AccountGroup = {
	key: AccountGroupKey;
	accounts: Account[];
	/** The balances of the live (not archived) Accounts added up per currency, in order of first appearance. */
	totals: { currency: string; minor: bigint }[];
};

const GROUP_OF: Record<Account['type'], AccountGroupKey> = {
	checking: 'cash',
	savings: 'cash',
	cash: 'cash',
	other: 'cash',
	credit_card: 'debt',
	loan: 'debt',
	line_of_credit: 'debt',
	investment: 'investment'
};

const ORDER: AccountGroupKey[] = ['cash', 'debt', 'investment'];

/** Splits Accounts into cash (everyday and savings), debts (cards and loans) and investments, empty groups left out. */
export function groupAccounts(accounts: Account[]): AccountGroup[] {
	const groups: AccountGroup[] = ORDER.map((key) => ({ key, accounts: [], totals: [] }));
	for (const a of accounts) {
		const g = groups[ORDER.indexOf(GROUP_OF[a.type])];
		g.accounts.push(a);
		if (a.archived) continue;
		const total = g.totals.find((x) => x.currency === a.currency);
		if (total) total.minor += minorOf(a.balance);
		else g.totals.push({ currency: a.currency, minor: minorOf(a.balance) });
	}
	return groups.filter((g) => g.accounts.length > 0);
}
