// Recurring charge suggestions: pure helpers for the Recurring page's "suggested from your transactions" section.
import type { components } from '#lib/api/schema.js';
import type { RecurringCharge } from './recurring.js';

export type ChargeSuggestion = components['schemas']['ChargeSuggestion'];
export type AcceptInput = components['schemas']['AcceptChargeSuggestionInput'];

/** What identifies a suggestion on the screen (and for dismissing it). */
export function suggestionKey(
	s: Pick<ChargeSuggestion, 'scope' | 'merchantKey' | 'sign' | 'accountId'>
): string {
	return `${s.scope}|${s.merchantKey}|${s.sign}|${s.accountId}`;
}

/**
 * Whether accepting can also create a rule: not when the lines are the User's alone inside a Household (a rule
 * belongs to the Household or to the User outside any Household: this one would have no set).
 */
export function canCreateRule(s: Pick<ChargeSuggestion, 'householdId' | 'shared'>): boolean {
	return !s.householdId || s.shared;
}

/** The schedule the form starts from: anchored on the first line to match past lines, else on the next due date. */
export function draftSchedule(
	s: ChargeSuggestion,
	matchPast: boolean
): ChargeSuggestion['schedule'] {
	return matchPast ? s.schedule : { ...s.schedule, start: s.nextStart };
}

/** The form's starting values: a charge named after the Merchant, as the lines showed it. It is only a draft. */
export function draftOfSuggestion(s: ChargeSuggestion, matchPast = true): RecurringCharge {
	return {
		id: '',
		name: s.merchant,
		amount: s.amount,
		currentAmount: s.amount,
		accountId: s.accountId,
		categoryId: s.categoryId,
		householdId: s.householdId,
		shared: s.shared,
		schedule: draftSchedule(s, matchPast),
		graceDays: s.graceDays,
		archived: false,
		createdAt: '',
		updatedAt: ''
	};
}

/** The accept request for an edited charge; the rule is only possible with a category. */
export function acceptBody(
	s: ChargeSuggestion,
	charge: AcceptInput['charge'],
	options: { matchPast: boolean; createRule: boolean }
): AcceptInput {
	return {
		scope: s.scope,
		merchantKey: s.merchantKey,
		sign: s.sign,
		accountId: s.accountId,
		charge,
		matchPast: options.matchPast,
		createRule: options.createRule && Boolean(charge.categoryId) && canCreateRule(s)
	};
}
