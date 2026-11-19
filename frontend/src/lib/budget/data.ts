// Loaders of the budget screens.
import { api } from '#lib/api/client.js';
import { request, type Result } from '#lib/ledger/request.js';
import type { RecurringCharge } from './scenario.js';

/** The charges in a scope's plan: a Household's Shared ones, or the User's own for a personal Scenario. */
export function chargesInScope(
	charges: RecurringCharge[],
	scope: { householdId?: string; userId?: string }
): RecurringCharge[] {
	return charges.filter((c) =>
		scope.householdId
			? c.shared && c.householdId === scope.householdId
			: !c.shared && c.ownerUserId === scope.userId
	);
}

/** The active Recurring charges a Scenario of this scope may remove or replace. */
export async function loadScopeCharges(scope: {
	householdId?: string;
	userId?: string;
}): Promise<Result<RecurringCharge[]>> {
	const res = await request(
		api.GET('/recurring-charges', {
			params: { query: scope.householdId ? { householdId: scope.householdId } : {} }
		})
	);
	return res.ok ? { ok: true, data: chargesInScope(res.data, scope) } : res;
}
