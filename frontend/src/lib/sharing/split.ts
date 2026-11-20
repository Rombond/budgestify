// Split rules in the UI (ADR 0013): a form draft turned into the API's SplitRule, and the reverse. Percentages
// are integers of basis points (1/10000) and amounts integers of minor units, never floats (ADR 0001).
import type { components } from '#lib/api/schema.js';
import type { Key } from '#lib/i18n/index.svelte.js';
import { amountText, minorOf, parseAmount, toMoney } from '#lib/ledger/money.js';

export type SplitRule = components['schemas']['SplitRule'];
export type SplitKind = components['schemas']['SplitKind'];

/** Someone a line can be split with: a Member (User id) or a Guest (Guest id). */
export type Participant = { id: string; name: string; guest: boolean };

/** What the form holds while the User edits a rule (everything as typed text). */
export type Draft = {
	kind: SplitKind;
	/** Ids that share (equal, income-proportional). */
	selected: string[];
	/** Typed percentage per id (fixed shares). */
	percents: Record<string, string>;
	/** Typed amount per id (exact amounts). */
	amounts: Record<string, string>;
};

export type BuildContext = {
	/** Every id that may take part. Naming all of them is the same as naming none. */
	participants: string[];
	/** The line's currency and amount (exact amounts), in minor units of the line, positive. */
	currency?: string;
	total?: bigint;
	/** The default rule names no Members for equal and income-proportional (the API refuses it). */
	allowSubset: boolean;
	decimal: '.' | ',';
};

export type Built = { ok: true; rule: SplitRule } | { ok: false; error: Key };

const TOTAL_BP = 10000;

/** Basis points of a typed percentage ("33.33", "33,3", "50"): at most two decimals, 0 to 100. Null otherwise. */
export function parsePercent(input: string): number | null {
	const m = /^(\d{1,3})(?:[.,](\d{0,2}))?$/.exec(input.trim());
	if (!m) return null;
	const bp = Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'));
	return bp <= TOTAL_BP ? bp : null;
}

/** Basis points as a percentage to type or show ("33.33", "50"), in the language's decimal separator. */
export function percentText(bp: number, decimal: '.' | ','): string {
	const whole = Math.trunc(bp / 100);
	const frac = String(bp % 100)
		.padStart(2, '0')
		.replace(/0+$/, '');
	return frac ? `${whole}${decimal}${frac}` : String(whole);
}

/** A draft that starts from no rule yet: equal across everyone. */
export function emptyDraft(participants: string[]): Draft {
	return { kind: 'equal', selected: [...participants], percents: {}, amounts: {} };
}

/** The draft of an existing rule (null: equal across everyone). */
export function draftOf(
	rule: SplitRule | null | undefined,
	participants: string[],
	decimal: '.' | ',' = '.'
): Draft {
	if (!rule) return emptyDraft(participants);
	const draft = emptyDraft(participants);
	draft.kind = rule.kind;
	if (rule.memberIds?.length) draft.selected = [...rule.memberIds];
	for (const s of rule.shares ?? []) {
		if (s.basisPoints !== undefined)
			draft.percents[s.memberId] = percentText(s.basisPoints, decimal);
		if (s.amount)
			draft.amounts[s.memberId] = amountText(minorOf(s.amount), s.amount.currency, decimal);
	}
	if (rule.kind === 'fixed_shares' || rule.kind === 'exact_amounts') {
		draft.selected = (rule.shares ?? []).map((s) => s.memberId);
	}
	return draft;
}

/** The API's rule for a draft, or the message key of what is wrong with it. */
export function buildRule(draft: Draft, ctx: BuildContext): Built {
	if (draft.kind === 'equal' || draft.kind === 'income_proportional') {
		// the server accepts current Members and live Guests only: anyone else (a former Member) is dropped
		const named = ctx.participants.filter((id) => draft.selected.includes(id));
		if (named.length === 0) return { ok: false, error: 'split.error.noMembers' };
		const all = named.length === ctx.participants.length;
		return {
			ok: true,
			rule: all || !ctx.allowSubset ? { kind: draft.kind } : { kind: draft.kind, memberIds: named }
		};
	}
	if (draft.kind === 'fixed_shares') {
		const shares: NonNullable<SplitRule['shares']> = [];
		let sum = 0;
		for (const id of ctx.participants) {
			const text = draft.percents[id]?.trim() ?? '';
			if (text === '') continue;
			const bp = parsePercent(text);
			if (bp === null) return { ok: false, error: 'split.error.percent' };
			if (bp === 0) continue;
			sum += bp;
			shares.push({ memberId: id, basisPoints: bp });
		}
		if (shares.length === 0 || sum !== TOTAL_BP)
			return { ok: false, error: 'split.error.percentSum' };
		return { ok: true, rule: { kind: 'fixed_shares', shares } };
	}
	// exact amounts: a Transaction only, summing to the line
	if (!ctx.currency || ctx.total === undefined)
		return { ok: false, error: 'split.error.exactLine' };
	const shares: NonNullable<SplitRule['shares']> = [];
	let sum = 0n;
	for (const id of ctx.participants) {
		const text = draft.amounts[id]?.trim() ?? '';
		if (text === '') continue;
		const minor = parseAmount(text, ctx.currency, ctx.decimal);
		if (minor === null || minor < 0n) return { ok: false, error: 'split.error.amount' };
		if (minor === 0n) continue;
		sum += minor;
		shares.push({ memberId: id, amount: toMoney(minor, ctx.currency) });
	}
	if (shares.length === 0 || sum !== ctx.total)
		return { ok: false, error: 'split.error.amountSum' };
	return { ok: true, rule: { kind: 'exact_amounts', shares } };
}

/** The ids a rule names (Members of memberIds, or of shares). Empty for "everyone". */
export function namedIds(rule: SplitRule | null | undefined): string[] {
	if (!rule) return [];
	return rule.shares?.length ? rule.shares.map((s) => s.memberId) : (rule.memberIds ?? []);
}

/**
 * A rule as stored in the sharing History (versioned JSON: shares as `member`/`bp`/`minor`/`currency`) in the
 * API's shape, or null when it is not one.
 */
export function ruleOfStored(raw: unknown): SplitRule | null {
	if (!raw || typeof raw !== 'object') return null;
	const r = raw as Record<string, unknown>;
	const kinds: SplitKind[] = ['equal', 'income_proportional', 'fixed_shares', 'exact_amounts'];
	if (!kinds.includes(r.kind as SplitKind)) return null;
	const rule: SplitRule = { kind: r.kind as SplitKind };
	if (Array.isArray(r.memberIds)) rule.memberIds = r.memberIds.map(String);
	if (Array.isArray(r.shares)) {
		rule.shares = r.shares.map((s: Record<string, unknown>) => {
			const share: NonNullable<SplitRule['shares']>[number] = { memberId: String(s.member) };
			if (typeof s.bp === 'number') share.basisPoints = s.bp;
			if (typeof s.minor === 'number' || typeof s.minor === 'string')
				share.amount = { minor: String(s.minor), currency: String(s.currency ?? '') };
			return share;
		});
	}
	return rule;
}

/**
 * The rule without the ids that are no longer offered (former Members), to send it again unchanged otherwise.
 * Null when dropping them would change what it means (shares that no longer add up, or nobody left).
 */
export function withoutFormer(rule: SplitRule, current: string[]): SplitRule | null {
	const named = namedIds(rule);
	if (named.every((id) => current.includes(id))) return rule;
	if (rule.shares?.length) return null;
	const kept = named.filter((id) => current.includes(id));
	return kept.length > 0 ? { ...rule, memberIds: kept } : null;
}
