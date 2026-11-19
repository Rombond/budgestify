// Layout of the Cashflow Sankey: three columns (sources, the budget, uses) of stacked nodes joined by ribbons.
// Geometry only: amounts are turned into pixels with Number(), never summed or displayed from it.
import { minorOf, type Money } from '#lib/ledger/money.js';
import type { components } from '#lib/api/schema.js';

export type Cashflow = components['schemas']['Cashflow'];
export type CashflowNode = components['schemas']['CashflowNode'];

export type PlacedNode = CashflowNode & {
	column: 0 | 1 | 2;
	x: number;
	y: number;
	height: number;
	amount: Money;
};
export type PlacedLink = {
	source: string;
	target: string;
	amount: Money;
	/** Cubic path along the centre of the ribbon, stroked with `width`. */
	path: string;
	width: number;
	/** The node the ribbon is coloured after: the category side, not the budget. */
	tint: string;
};
export type Layout = { width: number; height: number; nodes: PlacedNode[]; links: PlacedLink[] };

/** The column of a node: sources and deficit left, the budget in the middle, everything else right. */
export function columnOf(kind: CashflowNode['kind']): 0 | 1 | 2 {
	if (kind === 'income' || kind === 'income_other' || kind === 'deficit') return 0;
	return kind === 'budget' ? 1 : 2;
}

export const NODE_WIDTH = 12;
export const NODE_GAP = 28;

/**
 * Places the nodes in `width` x `height` pixels, leaving `margin` on each side for labels. Every column is
 * centred vertically and shares one scale, so ribbons keep their proportions.
 */
export function layoutCashflow(
	flow: Pick<Cashflow, 'nodes' | 'links'>,
	width: number,
	margin: number,
	nodeGap = NODE_GAP
): Layout {
	const columns: PlacedNode[][] = [[], [], []];
	const incoming = new Set(flow.links.map((l) => l.target));
	const amountOf = (n: CashflowNode, currency: string): Money => {
		// a node carries what flows through it: its outgoing links, or its incoming ones for a sink
		const sum = flow.links
			.filter((l) => (incoming.has(n.id) ? l.target === n.id : l.source === n.id))
			.reduce((s, l) => s + minorOf(l.amount), 0n);
		return { minor: sum.toString(), currency };
	};
	const currency = flow.links[0]?.amount.currency ?? '';
	for (const n of flow.nodes) {
		const column = columnOf(n.kind);
		columns[column].push({ ...n, column, x: 0, y: 0, height: 0, amount: amountOf(n, currency) });
	}

	const most = Math.max(1, ...columns.map((c) => c.length));
	const height = Math.max(240, most * 56);
	// the budget node carries everything: it is the largest sum
	const flowTotal = Number(
		columns.reduce((max, col) => {
			const sum = col.reduce((s, n) => s + minorOf(n.amount), 0n);
			return sum > max ? sum : max;
		}, 0n)
	);
	const scale = flowTotal > 0 ? (height - nodeGap * (most - 1)) / flowTotal : 0;
	const xs = [margin, (width - NODE_WIDTH) / 2, width - margin - NODE_WIDTH];

	for (const [i, col] of columns.entries()) {
		const used =
			col.reduce((s, n) => s + Math.max(1.5, Number(minorOf(n.amount)) * scale), 0) +
			nodeGap * Math.max(0, col.length - 1);
		let y = (height - used) / 2;
		for (const n of col) {
			n.x = xs[i];
			n.y = y;
			n.height = Math.max(1.5, Number(minorOf(n.amount)) * scale);
			y += n.height + nodeGap;
		}
	}

	const byId = new Map(columns.flat().map((n) => [n.id, n]));
	const outCursor = new Map<string, number>();
	const inCursor = new Map<string, number>();
	const links: PlacedLink[] = [];
	const order = (id: string) => flow.nodes.findIndex((n) => n.id === id);
	const sorted = [...flow.links].sort(
		(a, b) => order(a.source) - order(b.source) || order(a.target) - order(b.target)
	);
	for (const l of sorted) {
		const s = byId.get(l.source);
		const t = byId.get(l.target);
		if (!s || !t) continue;
		const w = Math.max(1, Number(minorOf(l.amount)) * scale);
		const sy = s.y + (outCursor.get(s.id) ?? 0) + w / 2;
		const ty = t.y + (inCursor.get(t.id) ?? 0) + w / 2;
		outCursor.set(s.id, (outCursor.get(s.id) ?? 0) + w);
		inCursor.set(t.id, (inCursor.get(t.id) ?? 0) + w);
		const x0 = s.x + NODE_WIDTH;
		const x1 = t.x;
		const mid = (x0 + x1) / 2;
		links.push({
			source: l.source,
			target: l.target,
			amount: l.amount,
			path: `M${x0},${sy} C${mid},${sy} ${mid},${ty} ${x1},${ty}`,
			width: w,
			tint: s.column === 1 ? t.id : s.id
		});
	}
	return { width, height, nodes: columns.flat(), links };
}
