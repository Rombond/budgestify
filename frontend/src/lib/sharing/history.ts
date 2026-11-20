// The sharing History (`household_sharing` entries, ADR 0013) read into what the UI shows: default rule versions,
// a line's override or payer, Settlement events. Snapshots are versioned JSON (`v`: 1) and may be hidden.
import type { components } from '#lib/api/schema.js';
import { ruleOfStored, type SplitRule } from './split.js';

export type AuditEntry = components['schemas']['AuditEntry'];

export type Described =
	| { subject: 'default_rule'; effectiveFrom: string; rule: SplitRule | null }
	| {
			subject: 'transaction';
			transactionId: string;
			rule: SplitRule | null;
			paidByMemberId: string | null;
			cleared: boolean;
	  }
	| {
			subject: 'settlement';
			settlementId: string;
			from: string;
			to: string;
			amount: { minor: string; currency: string } | null;
			status: string;
			previous: string | null;
	  }
	| { subject: 'unknown' };

const obj = (v: unknown): Record<string, unknown> | null =>
	v && typeof v === 'object' ? (v as Record<string, unknown>) : null;

/** What an entry is about, from its after snapshot (before for a delete). */
export function describe(e: AuditEntry): Described {
	const after = obj(e.after);
	const before = obj(e.before);
	const snap = after ?? before;
	if (!snap) return { subject: 'unknown' };
	switch (snap.subject) {
		case 'default_rule':
			return {
				subject: 'default_rule',
				effectiveFrom: String(snap.effectiveFrom ?? ''),
				rule: ruleOfStored(snap.rule)
			};
		case 'transaction':
			return {
				subject: 'transaction',
				transactionId: String(snap.transactionId ?? ''),
				rule: ruleOfStored(snap.rule),
				paidByMemberId: snap.paidByMemberId ? String(snap.paidByMemberId) : null,
				cleared: after === null
			};
		case 'settlement': {
			const a = obj(snap.amount);
			return {
				subject: 'settlement',
				settlementId: String(snap.settlementId ?? ''),
				from: String(snap.from ?? ''),
				to: String(snap.to ?? ''),
				amount: a ? { minor: String(a.minor), currency: String(a.currency) } : null,
				status: String(snap.status ?? ''),
				previous: before?.status ? String(before.status) : null
			};
		}
		default:
			return { subject: 'unknown' };
	}
}

export type RuleVersion = {
	id: string;
	effectiveFrom: string;
	rule: SplitRule | null;
	at: string;
	actorId?: string;
};

/**
 * The versions of the Household's default rule, from the entries that set it: latest start date first. A later
 * change for the same start date replaces the earlier one (the server keeps one rule per date), so only the most
 * recent change of each date is listed. (The first rule, equal across everyone, has no entry.)
 */
export function ruleVersions(entries: AuditEntry[]): RuleVersion[] {
	const byDate = new Map<string, RuleVersion>();
	for (const e of entries) {
		const d = describe(e);
		if (d.subject !== 'default_rule' || !d.effectiveFrom) continue;
		const v = {
			id: e.id,
			effectiveFrom: d.effectiveFrom,
			rule: d.rule,
			at: e.at,
			actorId: e.actorId
		};
		const seen = byDate.get(v.effectiveFrom);
		if (!seen || seen.at < v.at) byDate.set(v.effectiveFrom, v);
	}
	return [...byDate.values()].sort((a, b) => b.effectiveFrom.localeCompare(a.effectiveFrom));
}

/** The version in force on a date (the latest that has started) and the ones still to come. */
export function versionStatus(
	versions: RuleVersion[],
	today: string
): { current?: string; upcoming: Set<string> } {
	const upcoming = new Set(versions.filter((v) => v.effectiveFrom > today).map((v) => v.id));
	return { current: versions.find((v) => v.effectiveFrom <= today)?.id, upcoming };
}
