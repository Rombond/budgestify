// The Cashflow screen's text side: what each category brought in or took out, and the dates of a month.
import { minorOf, type Money } from '#lib/ledger/money.js';
import type { Cashflow, CashflowNode } from './sankey.js';

export type BreakdownRow = {
	node: CashflowNode;
	amount: Money;
	/** Share of its side's total, 0 to 100 (rounded to 0.1). */
	share: number;
};

/** The income sources and the expense categories of a month, biggest first (the API's order), with their share. */
export function breakdown(flow: Pick<Cashflow, 'nodes' | 'links'>): {
	income: BreakdownRow[];
	expenses: BreakdownRow[];
} {
	const through = (n: CashflowNode, side: 'source' | 'target'): Money => {
		const links = flow.links.filter((l) => l[side] === n.id);
		const minor = links.reduce((s, l) => s + minorOf(l.amount), 0n);
		return { minor: minor.toString(), currency: links[0]?.amount.currency ?? '' };
	};
	const rows = (kinds: CashflowNode['kind'][], side: 'source' | 'target') => {
		const found = flow.nodes
			.filter((n) => kinds.includes(n.kind))
			.map((node) => ({ node, amount: through(node, side) }));
		const total = found.reduce((s, r) => s + minorOf(r.amount), 0n);
		return found.map((r) => ({
			...r,
			share: total > 0n ? Number((minorOf(r.amount) * 1000n) / total) / 10 : 0
		}));
	};
	return {
		income: rows(['income', 'income_other'], 'source'),
		expenses: rows(['expense', 'expense_other'], 'target')
	};
}

/** The first and last day of a YYYY-MM month, as YYYY-MM-DD (for the Transactions filter). */
export function monthRange(month: string): { from: string; to: string } {
	const [y, m] = month.split('-').map(Number);
	const last = new Date(Date.UTC(y, m, 0)).getUTCDate();
	return { from: `${month}-01`, to: `${month}-${String(last).padStart(2, '0')}` };
}
