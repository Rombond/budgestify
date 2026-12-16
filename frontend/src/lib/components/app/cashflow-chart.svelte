<script lang="ts">
	import { resolve } from '$app/paths';
	import { nodeQuery, shareOf } from '#lib/budget/cashflow.js';
	import {
		layoutCashflow,
		NODE_WIDTH,
		type Cashflow,
		type CashflowNode,
		type PlacedLink,
		type PlacedNode
	} from '#lib/budget/sankey.js';
	import { formatMoney, formatPercent } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';

	/**
	 * A month's Cashflow: a Sankey of income → budget → spending, one column per category level. A node and its
	 * ribbon open the Transactions behind them.
	 */
	let {
		flow,
		names,
		month,
		householdId,
		summary = false
	}: {
		flow: Cashflow;
		names: Map<string, string>;
		month: string;
		/** The Household the diagram is about; the personal view without. */
		householdId?: string;
		/** Say the month's totals above the diagram. */
		summary?: boolean;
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

	const labelWidth = $derived(Math.min(170, Math.max(130, width * 0.2)));
	const layout = $derived(width > 0 ? layoutCashflow(flow, width, labelWidth) : null);
	const nodeById = $derived(new Map(layout?.nodes.map((n) => [n.id, n])));
	const currency = $derived(flow.currency ?? '');

	/** Truncates to what fits the label column (about 6.5 px per character at 11 px). */
	function fit(text: string): string {
		const max = Math.max(6, Math.floor((labelWidth - 8) / 6.5));
		return text.length > max ? `${text.slice(0, max - 1)}…` : text;
	}
	const money = (m: { minor: string | number; currency: string }) =>
		formatMoney(minorOf(m), m.currency);

	/** "Groceries: $120.00 · 12%", what a node says in full. */
	function describe(n: PlacedNode): string {
		return `${label(n)}: ${figures(n)}`;
	}
	function figures(n: PlacedNode): string {
		const share = shareOf(flow, n, n.amount);
		return share === null ? money(n.amount) : `${money(n.amount)} · ${formatPercent(share)}`;
	}
	function href(n: PlacedNode): string | undefined {
		const query = nodeQuery(n, month, householdId);
		return query === null ? undefined : `${resolve('/(app)/transactions')}?${query}`;
	}
</script>

{#snippet ribbon(l: PlacedLink, n: PlacedNode)}
	<path d={l.path} class={`link tint-${n.kind}`}>
		<title>{describe(n)}</title>
	</path>
{/snippet}

{#snippet mark(n: PlacedNode)}
	{@const x =
		n.side === 'budget' ? n.x + NODE_WIDTH / 2 : n.side === 'in' ? n.x - 6 : n.x + NODE_WIDTH + 6}
	<g>
		<rect x={n.x} y={n.y} width={NODE_WIDTH} height={n.height} class={`node tint-${n.kind}`} />
		<!-- a thin node is hard to hit: its label and a margin around it are part of the target -->
		<rect
			x={n.side === 'in' ? n.x - labelWidth : n.x}
			y={n.y + Math.min(0, n.height / 2 - 15)}
			width={n.side === 'budget' ? NODE_WIDTH : labelWidth + NODE_WIDTH}
			height={Math.max(30, n.height)}
			fill="transparent"
		/>
		<text
			{x}
			y={n.side === 'budget' ? n.y - 8 : n.y + n.height / 2 - 2}
			text-anchor={n.side === 'budget' ? 'middle' : n.side === 'in' ? 'end' : 'start'}
			class="label fill-foreground text-[11px]"
			aria-hidden="true"
		>
			{fit(label(n))}
			{#if n.side !== 'budget'}
				<tspan {x} dy="13" class="fill-muted-foreground tabular-nums">{figures(n)}</tspan>
			{/if}
		</text>
		<title>{describe(n)}</title>
	</g>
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
	<div class="sankey w-full overflow-x-auto" bind:clientWidth={width}>
		{#if layout}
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
	.sankey {
		--flow-income: oklch(0.62 0.14 155);
		--flow-expense: oklch(0.62 0.16 25);
		--flow-budget: oklch(0.55 0.02 260);
		--flow-savings: oklch(0.6 0.13 235);
		--flow-deficit: oklch(0.65 0.17 60);
	}
	:global(.dark) .sankey {
		--flow-income: oklch(0.75 0.14 155);
		--flow-expense: oklch(0.74 0.15 25);
		--flow-budget: oklch(0.7 0.02 260);
		--flow-savings: oklch(0.74 0.12 235);
		--flow-deficit: oklch(0.78 0.15 60);
	}
	.link {
		opacity: 0.35;
	}
	.link:hover {
		opacity: 0.6;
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
	.tint-income,
	.tint-income_other {
		fill: var(--flow-income);
	}
	.tint-expense,
	.tint-expense_other {
		fill: var(--flow-expense);
	}
	.tint-budget {
		fill: var(--flow-budget);
	}
	.tint-savings {
		fill: var(--flow-savings);
	}
	.tint-deficit {
		fill: var(--flow-deficit);
	}
</style>
