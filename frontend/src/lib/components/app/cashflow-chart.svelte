<script lang="ts">
	import { resolve } from '$app/paths';
	import { nodeQuery, shareOf } from '#lib/budget/cashflow.js';
	import {
		layoutCashflow,
		levels,
		NODE_WIDTH,
		STACK,
		stackCashflow,
		type Cashflow,
		type CashflowNode,
		type PlacedLink,
		type PlacedNode
	} from '#lib/budget/sankey.js';
	import HueIcon from '#lib/components/app/hue-icon.svelte';
	import { type CategoryLook } from '#lib/ledger/category-look.js';
	import { looks } from '#lib/ledger/looks.svelte.js';
	import { formatMoney, formatPercent } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import CoinsIcon from '@lucide/svelte/icons/coins';
	import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
	import HouseIcon from '@lucide/svelte/icons/house';
	import SproutIcon from '@lucide/svelte/icons/sprout';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	/**
	 * A month's Cashflow: a Sankey of income → budget → spending, one column per category level. A node and its
	 * ribbon open the Transactions behind them. On a narrow screen it runs from top to bottom, over the list of what the
	 * budget goes to.
	 */
	let {
		flow,
		names,
		month,
		householdId,
		summary = false,
		detailed = false
	}: {
		flow: Cashflow;
		names: Map<string, string>;
		month: string;
		/** The Household the diagram is about; the personal view without. */
		householdId?: string;
		/** Say the month's totals above the diagram. */
		summary?: boolean;
		/** On a narrow screen, list the subcategories too. */
		detailed?: boolean;
	} = $props();

	let width = $state(0);

	function label(n: Pick<CashflowNode, 'kind' | 'categoryId'>): string {
		switch (n.kind) {
			case 'budget':
				return t('home.flow.budget');
			case 'savings':
				return t('home.flow.savings');
			case 'deficit':
				return t('home.flow.deficit');
			case 'income_other':
				return t('home.flow.otherIncome');
			case 'expense_other':
				return t('home.flow.otherExpenses');
			default:
				return n.categoryId
					? (names.get(n.categoryId) ?? t('history.unknown'))
					: t('budget.caps.uncategorised');
		}
	}

	/** Under this width the columns would scroll sideways: the diagram is stacked instead. */
	const STACKED_UNDER = 640;
	/** The icon between a node and its label, with the space around it. */
	const ICON = 30;
	const ICON_ROOM = ICON + 12;

	function lookOf(n: Pick<CashflowNode, 'kind' | 'categoryId'>): CategoryLook {
		switch (n.kind) {
			case 'budget':
				return { icon: HouseIcon, hue: 'green' };
			case 'savings':
				return { icon: SproutIcon, hue: 'teal' };
			case 'deficit':
				return { icon: TriangleAlertIcon, hue: 'red' };
			case 'income_other':
				return { icon: CoinsIcon, hue: 'yellow' };
			case 'expense_other':
				return { icon: EllipsisIcon, hue: 'slate' };
			default:
				return looks.of(n.categoryId);
		}
	}
	const solid = (n: Pick<CashflowNode, 'kind' | 'categoryId'>) =>
		n.kind === 'budget' ? 'var(--brand)' : `var(--hue-${lookOf(n).hue}-solid)`;

	const stacked = $derived(width > 0 && width < STACKED_UNDER);
	const labelWidth = $derived(ICON_ROOM + Math.min(170, Math.max(118, width * 0.14)));
	const layout = $derived(width > 0 && !stacked ? layoutCashflow(flow, width, labelWidth) : null);
	const nodeById = $derived(new Map(layout?.nodes.map((n) => [n.id, n])));
	const stack = $derived(stacked ? stackCashflow(flow, width, 32) : null);

	type Row = { node: CashflowNode; amount: Money; depth: number };
	/** The lists of the stacked diagram: each side of the budget, subcategories under their parent. */
	const rows = $derived.by(() => {
		if (!stacked) return { in: [] as Row[], out: [] as Row[] };
		const level = levels(flow);
		const byId = new Map(flow.nodes.map((n) => [n.id, n]));
		const walk = (id: string, side: 1 | -1, depth: number): Row[] =>
			flow.links.flatMap((l) => {
				const [near, far] = side === 1 ? [l.source, l.target] : [l.target, l.source];
				const node = byId.get(far);
				if (near !== id || !node || level.get(far) !== side * (depth + 1)) return [];
				const row = { node, amount: l.amount, depth };
				return detailed ? [row, ...walk(far, side, depth + 1)] : [row];
			});
		const budget = flow.nodes.find((n) => n.kind === 'budget');
		return budget
			? { in: walk(budget.id, -1, 0), out: walk(budget.id, 1, 0) }
			: { in: [] as Row[], out: [] as Row[] };
	});
	const currency = $derived(flow.currency ?? '');

	/** Truncates to what fits the label column (about 7 px per character at 13 px). */
	function fit(text: string): string {
		const max = Math.max(6, Math.floor((labelWidth - ICON_ROOM - 4) / 7));
		return text.length > max ? `${text.slice(0, max - 1)}…` : text;
	}
	const money = (m: { minor: string | number; currency: string }) =>
		formatMoney(minorOf(m), m.currency);

	type Figure = Pick<CashflowNode, 'kind' | 'categoryId'> & { amount: Money };
	/** "Groceries: $120.00 · 12%", what a node says in full. */
	function describe(n: Figure): string {
		return `${label(n)}: ${figures(n)}`;
	}
	function figures(n: Figure): string {
		const share = shareOf(flow, n, n.amount);
		return share === null ? money(n.amount) : `${money(n.amount)} · ${formatPercent(share)}`;
	}
	function href(n: CashflowNode): string | undefined {
		const query = nodeQuery(n, month, householdId);
		return query === null ? undefined : `${resolve('/(app)/transactions')}?${query}`;
	}
</script>

{#snippet ribbon(l: PlacedLink, n: PlacedNode)}
	<path d={l.path} class="link" fill={solid(n)}>
		<title>{describe(n)}</title>
	</path>
{/snippet}

{#snippet mark(n: PlacedNode)}
	{@const look = lookOf(n)}
	{@const Icon = look.icon}
	{@const middle = n.y + n.height / 2}
	{@const x =
		n.side === 'budget'
			? n.x + NODE_WIDTH / 2
			: n.side === 'in'
				? n.x - ICON_ROOM
				: n.x + NODE_WIDTH + ICON_ROOM}
	{@const iconX = n.side === 'in' ? n.x - 6 - ICON : n.x + NODE_WIDTH + 6}
	<g>
		<rect
			x={n.x}
			y={n.y}
			width={NODE_WIDTH}
			height={n.height}
			rx={Math.min(4, n.height / 2)}
			fill={solid(n)}
		/>
		<!-- a thin node is hard to hit: its label and a margin around it are part of the target -->
		<rect
			x={n.side === 'in' ? n.x - labelWidth : n.x}
			y={n.y + Math.min(0, n.height / 2 - 15)}
			width={n.side === 'budget' ? NODE_WIDTH : labelWidth + NODE_WIDTH}
			height={Math.max(30, n.height)}
			fill="transparent"
		/>
		{#if n.side !== 'budget'}
			<rect
				x={iconX}
				y={middle - ICON / 2}
				width={ICON}
				height={ICON}
				rx="8"
				fill="var(--hue-{look.hue})"
			/>
			<g style:color="var(--hue-{look.hue}-ink)">
				<Icon x={iconX + 7} y={middle - 8} size={16} />
			</g>
		{/if}
		<text
			{x}
			y={n.side === 'budget' ? n.y - 8 : middle - 2}
			text-anchor={n.side === 'budget' ? 'middle' : n.side === 'in' ? 'end' : 'start'}
			class="label fill-foreground text-[13px] font-semibold"
			aria-hidden="true"
		>
			{fit(label(n))}
			{#if n.side !== 'budget'}
				<tspan {x} dy="15" class="fill-muted-foreground text-xs font-normal tabular-nums">
					{figures(n)}
				</tspan>
			{/if}
		</text>
		<title>{describe(n)}</title>
	</g>
{/snippet}

{#snippet list(items: Row[], name: string)}
	<ul aria-label={name} class="flex flex-col">
		{#each items as r (r.node.id)}
			{@const to = href(r.node)}
			{@const figure = { ...r.node, amount: r.amount }}
			{@const look = lookOf(r.node)}
			{@const share = shareOf(flow, r.node, r.amount)}
			<li style:padding-left="{r.depth * 1.25}rem">
				<svelte:element
					this={to ? 'a' : 'div'}
					href={to}
					aria-label={to ? describe(figure) : undefined}
					class={[
						'flex min-h-11 items-center gap-3 rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring',
						to && 'hover:bg-muted/50'
					]}
				>
					<HueIcon icon={look.icon} hue={look.hue} size={r.depth ? 'xs' : 'sm'} />
					<span class={['min-w-0 flex-1 truncate', r.depth === 0 && 'font-semibold']}>
						{label(r.node)}
					</span>
					{#if share !== null}
						<span class="text-muted-foreground tabular-nums">{formatPercent(share)}</span>
					{/if}
					<span class="min-w-20 text-right font-semibold tabular-nums">{money(r.amount)}</span>
				</svelte:element>
			</li>
		{/each}
	</ul>
{/snippet}

{#snippet unconvertedNote()}
	{#if flow.unconverted.length > 0}
		<p class="text-sm text-muted-foreground">
			{t('home.flow.unconverted', { count: flow.unconverted.length, currency })}
		</p>
	{/if}
{/snippet}

{#if flow.nodes.length === 0}
	<p class="text-sm text-muted-foreground">{t('home.flow.empty')}</p>
	{@render unconvertedNote()}
{:else if flow.income && flow.expenses}
	{#if summary}
		<p class="text-sm text-muted-foreground tabular-nums">
			{t('home.flow.summary', {
				income: money(flow.income),
				expenses: money(flow.expenses),
				currency
			})}
		</p>
	{/if}
	<div class="w-full overflow-x-auto" bind:clientWidth={width}>
		{#if stack}
			{@render list(rows.in, t('cashflow.income'))}
			<svg
				viewBox={`0 0 ${width} ${STACK.bottom + STACK.bar}`}
				{width}
				height={STACK.bottom + STACK.bar}
				class="my-3 block"
				aria-hidden="true"
			>
				{#each stack.bars as b (b.id)}
					<path d={b.path} class="link" fill={solid(b.node)} />
					<rect
						x={b.x}
						y={b.row === 0 ? STACK.top : STACK.bottom}
						width={b.width}
						height={STACK.bar}
						rx="4"
						fill={solid(b.node)}
					/>
				{/each}
				<rect
					x={stack.budget.x}
					y={STACK.budgetTop}
					width={stack.budget.width}
					height={STACK.budgetHeight}
					rx="8"
					fill="var(--brand)"
				/>
				<text
					x={width / 2}
					y={STACK.budgetTop + 19}
					text-anchor="middle"
					class="fill-white text-[13px] font-semibold"
				>
					{t('home.flow.budget')}
				</text>
			</svg>
			{@render list(rows.out, t('cashflow.expenses'))}
		{:else if layout}
			<svg
				viewBox={`0 0 ${layout.width} ${layout.height}`}
				width={layout.width}
				height={layout.height}
				role="group"
				aria-label={t('home.flow.label')}
				class="block max-w-none"
			>
				<!-- eslint-disable svelte/no-navigation-without-resolve -- href() resolves the path -->
				{#each layout.links as l (`${l.source}>${l.target}`)}
					{@const n = nodeById.get(l.subject)}
					{#if n}
						{@const to = href(n)}
						{#if to}
							<!-- the node is the keyboard's way to the same list -->
							<a href={to} tabindex="-1" aria-hidden="true">{@render ribbon(l, n)}</a>
						{:else}
							{@render ribbon(l, n)}
						{/if}
					{/if}
				{/each}
				{#each layout.nodes as n (n.id)}
					{@const to = href(n)}
					{#if to}
						<a href={to} aria-label={describe(n)} class="target">{@render mark(n)}</a>
					{:else}
						<g role="img" aria-label={describe(n)}>{@render mark(n)}</g>
					{/if}
				{/each}
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			</svg>
		{/if}
	</div>
	{@render unconvertedNote()}
	<p class="text-xs text-muted-foreground">{t('home.flow.hint')}</p>
{/if}

<style>
	.link {
		opacity: var(--ribbon);
	}
	.link:hover {
		opacity: calc(var(--ribbon) + 0.2);
	}
	.label {
		/* labels of inner columns lie over ribbons */
		paint-order: stroke;
		stroke: var(--card);
		stroke-width: 3px;
		stroke-linejoin: round;
	}
	.target:hover .label,
	.target:focus-visible .label {
		text-decoration: underline;
	}
	.target:focus-visible {
		outline: 2px solid var(--ring);
		outline-offset: 1px;
	}
</style>
