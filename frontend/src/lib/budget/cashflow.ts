// The Cashflow diagram's text side: a node's share of its side, and the Transactions behind it.
import { EMPTY_FILTERS, filtersToParams, type TransactionFilters } from '#lib/ledger/filters.js';
import { minorOf, type Money } from '#lib/ledger/money.js';
import type { Cashflow, CashflowNode } from './sankey.js';

/**
 * The share of a node, 0 to 1 (rounded to 0.1 %): of the month's spending for an expense, of its income for an
 * income source. Null for the budget, savings and a deficit, which are part of neither.
 */
export function shareOf(
	flow: Pick<Cashflow, 'income' | 'expenses'>,
	node: Pick<CashflowNode, 'kind'>,
	amount: Money
): number | null {
	const expense = node.kind === 'expense' || node.kind === 'expense_other';
	const income = node.kind === 'income' || node.kind === 'income_other';
	const whole = expense ? flow.expenses : income ? flow.income : undefined;
	const total = whole ? minorOf(whole) : 0n;
	return total > 0n ? Number((minorOf(amount) * 1000n + total / 2n) / total) / 1000 : null;
}

/**
 * The query of the Transactions list behind a node: the month's, of its category and subcategories or without
 * category, only the lines the diagram counts (the User's own in the personal view, a Household's Shared ones
 * otherwise). Null when no filter describes the node (a grouped rest, savings, a deficit).
 */
export function nodeQuery(
	node: Pick<CashflowNode, 'kind' | 'categoryId'>,
	month: string,
	householdId?: string
): string | null {
	const filters: TransactionFilters = {
		...EMPTY_FILTERS,
		...monthRange(month),
		owner: householdId ? 'shared' : 'me',
		noTransfers: true
	};
	switch (node.kind) {
		case 'budget':
			break;
		case 'income':
		case 'expense':
			if (node.categoryId) filters.categoryId = node.categoryId;
			else {
				filters.uncategorised = true;
				filters.sign = node.kind === 'income' ? 'in' : 'out';
			}
			break;
		default:
			return null;
	}
	return filtersToParams(filters).toString();
}

/** The first and last day of a YYYY-MM month, as YYYY-MM-DD (for the Transactions filter). */
export function monthRange(month: string): { from: string; to: string } {
	const [y, m] = month.split('-').map(Number);
	const last = new Date(Date.UTC(y, m, 0)).getUTCDate();
	return { from: `${month}-01`, to: `${month}-${String(last).padStart(2, '0')}` };
}
