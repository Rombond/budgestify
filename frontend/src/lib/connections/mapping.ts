// Pure logic of the bank connection screens: what a User decides per bank account, and the request it makes.
import type { components } from '#lib/api/schema.js';
import type { Account } from '#lib/ledger/data.js';

export type BankConnection = components['schemas']['BankConnection'];
export type BankAccount = components['schemas']['BankConnectionAccount'];
export type AccountMapping = components['schemas']['AccountMapping'];

/** What the User picked for one bank account: nothing yet, an existing Account, a new one, or ignore. */
export type Choice =
	| { kind: 'unset' }
	| { kind: 'existing'; accountId: string }
	| { kind: 'new'; name: string }
	| { kind: 'ignore' };

/**
 * The Accounts a User may map bank accounts to (the server refuses others, ADR 0008): their own, and joint ones
 * of Households they administer; not archived, and not already fed by another live connection.
 */
export function mappableAccounts(
	accounts: Account[],
	userId: string,
	adminHouseholdIds: Set<string>,
	linkedElsewhere: Set<string>
): Account[] {
	return accounts.filter(
		(a) =>
			!a.archived &&
			!linkedElsewhere.has(a.id) &&
			(a.householdId ? adminHouseholdIds.has(a.householdId) : a.ownerUserId === userId)
	);
}

/** Account ids that connections other than `exceptId` map to. */
export function linkedAccountIds(connections: BankConnection[], exceptId: string): Set<string> {
	const ids = new Set<string>();
	for (const c of connections) {
		if (c.id === exceptId) continue;
		for (const a of c.accounts) if (a.accountId) ids.add(a.accountId);
	}
	return ids;
}

/** Accounts a bank account may feed: same currency (the server refuses otherwise), not archived. */
export function candidateAccounts(ba: BankAccount, accounts: Account[]): Account[] {
	if (!ba.currency) return [];
	return accounts.filter((a) => !a.archived && a.currency === ba.currency);
}

/**
 * The starting choice of a bank account: what the server holds, else a pick the User still has to make. A
 * mapping to an Account that is gone, archived or no longer allowed (not in `allowed`) is a pick to redo.
 */
export function initialChoice(ba: BankAccount, allowed: Account[]): Choice {
	if (ba.accountId) {
		return allowed.some((a) => a.id === ba.accountId)
			? { kind: 'existing', accountId: ba.accountId }
			: { kind: 'unset' };
	}
	if (ba.ignored) return { kind: 'ignore' };
	// no currency: it can only be ignored
	if (!ba.currency) return { kind: 'ignore' };
	return { kind: 'unset' };
}

/** A bank account the server has no decision for (new at the bank, or reset by a sync). */
export function isUndecided(ba: BankAccount): boolean {
	return !ba.accountId && !ba.ignored;
}

export function undecidedCount(c: BankConnection): number {
	return c.accounts.filter(isUndecided).length;
}

export function allDecided(choices: Record<string, Choice>, accounts: BankAccount[]): boolean {
	return accounts.every((a) => {
		const c = choices[a.externalId] ?? { kind: 'unset' };
		return c.kind !== 'unset' && !(c.kind === 'existing' && !c.accountId);
	});
}

/** The default name of a new Account, as the server builds it: "name ··mask". */
export function defaultAccountName(ba: BankAccount): string {
	return ba.mask ? `${ba.name} ··${ba.mask}` : ba.name;
}

/** The mappings to send: one per decided bank account. A new Account keeps the server's default name unless edited. */
export function toMappings(
	choices: Record<string, Choice>,
	accounts: BankAccount[]
): AccountMapping[] {
	const out: AccountMapping[] = [];
	for (const ba of accounts) {
		const c = choices[ba.externalId];
		if (!c) continue;
		if (c.kind === 'existing' && c.accountId) {
			out.push({ externalId: ba.externalId, accountId: c.accountId });
		} else if (c.kind === 'new') {
			const name = c.name.trim();
			out.push({
				externalId: ba.externalId,
				newAccount: name && name !== defaultAccountName(ba) ? { name } : {}
			});
		} else if (c.kind === 'ignore') {
			out.push({ externalId: ba.externalId, ignore: true });
		}
	}
	return out;
}

/** Whether a sync can run: at least one account feeds an Account and none is undecided. */
export function canSync(c: BankConnection): boolean {
	return undecidedCount(c) === 0 && c.accounts.some((a) => a.accountId);
}
