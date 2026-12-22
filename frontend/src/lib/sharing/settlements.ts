// Settlements (ADR 0013): which actions the current User may take on one, and which of their Transactions can
// prove one. The server decides (403/404); this only hides what the User certainly cannot do.
import type { components } from '#lib/api/schema.js';
import { minorOf } from '#lib/ledger/money.js';

export type Settlement = components['schemas']['Settlement'];
export type Balances = components['schemas']['Balances'];
export type Transaction = components['schemas']['Transaction'];

/** Someone in a Household's balances or Settlements. */
export type Party = { id: string; name: string; guest: boolean; former: boolean };

export type Actor = {
	/** The current User's id (their Member id). */
	me: string;
	/** Household admin. */
	isAdmin: boolean;
	parties: Map<string, Party>;
};

/** Whether the actor can act as `party` on a Settlement between `party` and `other`. */
function actsFor(a: Actor, party: string, other: string): boolean {
	if (party === a.me) return true;
	// an admin acts for a Guest or a former Member, never for the other side of their own Settlement
	const p = a.parties.get(party);
	// someone missing from the Household's people has left it: a former Member
	return a.isAdmin && other !== a.me && (!p || p.guest || p.former);
}

export type Actions = {
	/** The debtor or the creditor cancels a paid one. */
	cancel: boolean;
	/** The creditor confirms they were paid. */
	confirm: boolean;
	/** The creditor reopens a confirmed one (it stops counting). */
	reopen: boolean;
	/** Either party links their own line of the payment: it stops counting as income or spending. */
	match: boolean;
	/** The debtor or the creditor takes their own linked line back: it counts again as income or spending. */
	unlink: boolean;
};

export function settlementActions(s: Settlement, a: Actor): Actions {
	const creditor = actsFor(a, s.toMemberId, s.fromMemberId);
	const debtor = actsFor(a, s.fromMemberId, s.toMemberId);
	// the line linked on my own side, if any: mine to take back
	const ownLink =
		(s.fromMemberId === a.me && s.paidTransactionId) || (s.toMemberId === a.me && s.transactionId);
	return {
		cancel: s.status === 'paid' && (creditor || debtor),
		confirm: s.status === 'paid' && creditor,
		reopen: s.status === 'confirmed' && creditor,
		// each side sees, and links, only their own line
		match:
			s.status !== 'cancelled' &&
			((s.toMemberId === a.me && !s.transactionId) ||
				(s.fromMemberId === a.me && !s.paidTransactionId)),
		unlink: !!ownLink && s.status !== 'cancelled'
	};
}

/** A suggested payment: the debtor records it, the creditor may forgive it instead. */
export type SuggestionAction = 'pay' | 'forgive' | null;

export function suggestionAction(from: string, to: string, a: Actor): SuggestionAction {
	if (from === a.me) return 'pay';
	if (to === a.me) return 'forgive';
	// an admin records the payment of a Guest or former Member who owes
	if (a.isAdmin && actsFor(a, from, to)) return 'pay';
	return null;
}

const DAY = 86_400_000;
/** The first and last dates (YYYY-MM-DD) within `days` of a date. */
export function dateWindow(date: string, days: number): { from: string; to: string } {
	const at = Date.parse(`${date}T00:00:00Z`);
	const day = (ms: number) => new Date(ms).toISOString().slice(0, 10);
	return { from: day(at - days * DAY), to: day(at + days * DAY) };
}

/** Days between two YYYY-MM-DD dates (absolute). */
function daysApart(a: string, b: string): number {
	return Math.abs(Date.parse(`${a}T00:00:00Z`) - Date.parse(`${b}T00:00:00Z`)) / DAY;
}

/**
 * The Transactions that can prove a Settlement: `me`'s own line (not Shared; a Transfer leg counts), outside
 * any Household or in the Settlement's, of exactly the Settlement's amount and currency — an inflow for the
 * creditor, an outflow for the debtor — within 5 days of the Settlement's date, linked to no other Settlement.
 */
export function matchCandidates(
	s: Settlement,
	txs: Transaction[],
	me: string,
	linked: ReadonlySet<string>
): Transaction[] {
	// The debtor pays with an outflow and the creditor is paid with an inflow, so the sign to match depends on
	// which side `me` is. The server proves it the same way (settlements.go `matches`: -amount for the debtor).
	const expected = s.fromMemberId === me ? -minorOf(s.amount) : minorOf(s.amount);
	return txs.filter(
		(t) =>
			!t.shared &&
			(!t.householdId || t.householdId === s.householdId) &&
			t.ownerUserId === me &&
			!linked.has(t.id) &&
			t.amount.currency === s.amount.currency &&
			minorOf(t.amount) === expected &&
			daysApart(t.date, s.date) <= 5
	);
}

/** The lines and Settlements left out of the balances, as one list for the "incomplete" notice. */
export function leftOut(b: Balances): number {
	return b.unconverted.length + b.unresolved.length;
}

/** Whether someone new who shares a trip from `from` ('' for its beginning) re-divides expenses already settled. */
export function reopensSettled(
	settlements: { status: string; date: string }[],
	from: string
): boolean {
	return settlements.some((s) => s.status !== 'cancelled' && (!from || s.date >= from));
}
