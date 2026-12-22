// Layout of the Cashflow Sankey: sources, the budget, uses, with one more column per level of subcategories on
// either side. Geometry only: amounts are turned into pixels with Number(), never summed or displayed from it.
import { minorOf, type Money } from '#lib/ledger/money.js';
import type { components } from '#lib/api/schema.js';

export type Cashflow = components['schemas']['Cashflow'];
export type CashflowNode = components['schemas']['CashflowNode'];

export type PlacedNode = CashflowNode & {
	/** 0 is the leftmost column. */
	column: number;
	/** Which side of the budget the node is on. */
	side: 'in' | 'budget' | 'out';
	x: number;
	y: number;
	height: number;
	amount: Money;
};
export type PlacedLink = {
	source: string;
	target: string;
	amount: Money;
	/** Closed outline of the ribbon, filled: a thick stroke would fold over itself on a steep curve. */
	path: string;
	/** The node the ribbon is about: its end away from the budget. */
	subject: string;
};
export type Layout = { width: number; height: number; nodes: PlacedNode[]; links: PlacedLink[] };

type Flow = Pick<Cashflow, 'nodes' | 'links'>;

export const NODE_WIDTH = 12;
export const NODE_GAP = 28;
/** Room above and under the nodes: the two lines of a thin node's label, and the budget's label, stand out of it. */
export const LABEL_ROOM = 24;
/** The least room between two columns: a label fits over the ribbons. */
export const COLUMN_GAP = 130;

/** How far each node is from the budget: -1 for what flows into it, 1 for what it flows to, and so on outwards. */
export function levels(flow: Flow): Map<string, number> {
	const out = new Map<string, number>();
	const budget = flow.nodes.find((n) => n.kind === 'budget');
	if (!budget) return out;
	out.set(budget.id, 0);
	const queue = [budget.id];
	for (let id = queue.shift(); id !== undefined; id = queue.shift()) {
		const level = out.get(id)!;
		for (const l of flow.links) {
			const next =
				level >= 0 && l.source === id ? l.target : level <= 0 && l.target === id ? l.source : null;
			if (next === null || out.has(next)) continue;
			out.set(next, l.source === id ? level + 1 : level - 1);
			queue.push(next);
		}
	}
	return out;
}

/**
 * Places the nodes in at least `width` pixels (more when the columns need it), leaving `margin` on each side for
 * labels. Every column is centred vertically and shares one scale, so ribbons keep their proportions.
 */
export function layoutCashflow(
	flow: Flow,
	width: number,
	margin: number,
	nodeGap = NODE_GAP
): Layout {
	const level = levels(flow);
	const first = Math.min(0, ...level.values());
	const last = Math.max(0, ...level.values());
	const columns: PlacedNode[][] = Array.from({ length: last - first + 1 }, () => []);
	const currency = flow.links[0]?.amount.currency ?? '';
	const sum = (end: 'source' | 'target', id: string) =>
		flow.links.reduce((s, l) => (l[end] === id ? s + minorOf(l.amount) : s), 0n);
	for (const n of flow.nodes) {
		const at = level.get(n.id);
		if (at === undefined) continue;
		// what goes through a node is on its budget side: a parent may hold more than its subcategories
		const minor = sum(at < 0 ? 'source' : 'target', n.id).toString();
		columns[at - first].push({
			...n,
			column: at - first,
			side: at < 0 ? 'in' : at > 0 ? 'out' : 'budget',
			x: 0,
			y: 0,
			height: 0,
			amount: { minor, currency }
		});
	}

	const most = Math.max(1, ...columns.map((c) => c.length));
	const height = Math.max(240, most * 56);
	// the budget node carries everything: it is the largest sum
	const flowTotal = Number(
		columns.reduce((max, col) => {
			const total = col.reduce((s, n) => s + minorOf(n.amount), 0n);
			return total > max ? total : max;
		}, 0n)
	);
	const scale = flowTotal > 0 ? (height - nodeGap * (most - 1)) / flowTotal : 0;
	const gaps = columns.length - 1;
	const fullWidth = Math.max(width, 2 * margin + NODE_WIDTH + gaps * (NODE_WIDTH + COLUMN_GAP));
	const step = gaps > 0 ? (fullWidth - 2 * margin - NODE_WIDTH) / gaps : 0;

	// thin nodes are drawn thicker than their share, so a column may be taller than `height`
	const used = columns.map(
		(col) =>
			col.reduce((s, n) => s + Math.max(1.5, Number(minorOf(n.amount)) * scale), 0) +
			nodeGap * Math.max(0, col.length - 1)
	);
	const fullHeight = Math.max(height, ...used) + 2 * LABEL_ROOM;

	for (const [i, col] of columns.entries()) {
		let y = (fullHeight - used[i]) / 2;
		for (const n of col) {
			n.x = margin + i * step;
			n.y = y;
			n.height = Math.max(1.5, Number(minorOf(n.amount)) * scale);
			y += n.height + nodeGap;
		}
	}

	const byId = new Map(columns.flat().map((n) => [n.id, n]));
	const outCursor = new Map<string, number>();
	const inCursor = new Map<string, number>();
	const links: PlacedLink[] = [];
	const order = new Map(flow.nodes.map((n, i) => [n.id, i]));
	const sorted = [...flow.links].sort(
		(a, b) =>
			order.get(a.source)! - order.get(b.source)! || order.get(a.target)! - order.get(b.target)!
	);
	for (const l of sorted) {
		const s = byId.get(l.source);
		const t = byId.get(l.target);
		if (!s || !t) continue;
		const w = Math.max(1, Number(minorOf(l.amount)) * scale);
		const sy = s.y + (outCursor.get(s.id) ?? 0);
		const ty = t.y + (inCursor.get(t.id) ?? 0);
		outCursor.set(s.id, (outCursor.get(s.id) ?? 0) + w);
		inCursor.set(t.id, (inCursor.get(t.id) ?? 0) + w);
		const x0 = s.x + NODE_WIDTH;
		const x1 = t.x;
		const mid = (x0 + x1) / 2;
		links.push({
			source: l.source,
			target: l.target,
			amount: l.amount,
			path:
				`M${x0},${sy} C${mid},${sy} ${mid},${ty} ${x1},${ty} V${ty + w} ` +
				`C${mid},${ty + w} ${mid},${sy + w} ${x0},${sy + w} Z`,
			subject: s.side === 'in' ? s.id : t.id
		});
	}
	return { width: fullWidth, height: fullHeight, nodes: columns.flat(), links };
}
