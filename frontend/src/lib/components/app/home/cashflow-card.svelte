<script lang="ts">
	import { api } from '#lib/api/client.js';
	import { categoryNames } from '#lib/budget/caps.js';
	import {
		layoutCashflow,
		NODE_WIDTH,
		type Cashflow,
		type CashflowNode
	} from '#lib/budget/sankey.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { resolve } from '$app/paths';
	import HomeCard from './home-card.svelte';

	/** The month's Cashflow of a scope: a Sankey of income → budget → spending, with a table as its text form. */
	let { householdId, month }: { householdId?: string; month: string } = $props();

	let flow = $state<Cashflow | null>(null);
	let names = $state(new Map<string, string>());
	let error = $state('');
	let width = $state(0);

	$effect(() => {
		const scope = householdId ? { householdId } : {};
		let stale = false;
		flow = null;
		error = '';
		void Promise.all([
			request(api.GET('/budget/cashflow', { params: { query: { month, ...scope } } })),
			// a personal tree also holds lines booked in the categories of the Households the User belongs to
			...(householdId
				? [{ householdId }]
				: [{}, ...households.list.map((h) => ({ householdId: h.id }))]
			).map((query) => request(api.GET('/categories', { params: { query } })))
		]).then(([res, ...cats]) => {
			if (stale) return;
			names = new Map();
			for (const c of cats) if (c.ok) categoryNames(c.data, names);
			if (res.ok) flow = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});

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

	const labelWidth = $derived(Math.min(170, Math.max(84, width * 0.3)));
	const layout = $derived(flow && width > 0 ? layoutCashflow(flow, width, labelWidth) : null);
	const nodeById = $derived(new Map((flow?.nodes ?? []).map((n) => [n.id, n])));
	const currency = $derived(flow?.currency ?? '');

	/** Truncates to what fits the label column (about 6.5 px per character at 11 px). */
	function fit(text: string): string {
		const max = Math.max(6, Math.floor((labelWidth - 8) / 6.5));
		return text.length > max ? `${text.slice(0, max - 1)}…` : text;
	}
	const money = (m: { minor: string | number; currency: string }) =>
		formatMoney(minorOf(m), m.currency);
</script>

{#snippet unconvertedNote()}
	{#if flow && flow.unconverted.length > 0}
		<p class="text-sm text-muted-foreground">
			{t('home.flow.unconverted', { count: flow.unconverted.length, currency })}
		</p>
	{/if}
{/snippet}

<HomeCard
	id="home-flow"
	title={t('home.flow.heading')}
	href={`${resolve('/(app)/transactions')}`}
	loading={flow === null}
	{error}
>
	{#if flow && flow.nodes.length === 0}
		<p class="text-sm text-muted-foreground">{t('home.flow.empty')}</p>
		{@render unconvertedNote()}
	{:else if flow && flow.income && flow.expenses}
		<p class="text-sm text-muted-foreground tabular-nums">
			{t('home.flow.summary', {
				income: money(flow.income),
				expenses: money(flow.expenses),
				currency
			})}
		</p>
		<div class="sankey w-full" bind:clientWidth={width}>
			{#if layout}
				<svg
					viewBox={`0 0 ${layout.width} ${layout.height}`}
					width={layout.width}
					height={layout.height}
					role="img"
					aria-label={t('home.flow.label')}
					class="block h-auto max-w-full"
				>
					{#each layout.links as l (`${l.source}>${l.target}`)}
						{@const from = nodeById.get(l.source)}
						{@const to = nodeById.get(l.target)}
						<path
							d={l.path}
							fill="none"
							stroke-width={l.width}
							class={`link tint-${nodeById.get(l.tint)?.kind}`}
						>
							<title>{label(from!)} → {label(to!)}: {money(l.amount)}</title>
						</path>
					{/each}
					{#each layout.nodes as n (n.id)}
						<rect
							x={n.x}
							y={n.y}
							width={NODE_WIDTH}
							height={n.height}
							class={`node tint-${n.kind}`}
						>
							<title>{label(n)}: {money(n.amount)}</title>
						</rect>
						{@const left = n.column === 0}
						{@const middle = n.column === 1}
						<text
							x={middle ? n.x + NODE_WIDTH / 2 : left ? n.x - 6 : n.x + NODE_WIDTH + 6}
							y={middle ? n.y - 8 : n.y + n.height / 2 - 2}
							text-anchor={middle ? 'middle' : left ? 'end' : 'start'}
							class="fill-foreground text-[11px]"
							aria-hidden="true"
						>
							{fit(label(n))}
							{#if !middle}
								<tspan
									x={left ? n.x - 6 : n.x + NODE_WIDTH + 6}
									dy="13"
									class="fill-muted-foreground tabular-nums"
								>
									{money(n.amount)}
								</tspan>
							{/if}
						</text>
					{/each}
				</svg>
			{/if}
		</div>
		{@render unconvertedNote()}
		<p class="text-xs text-muted-foreground">{t('home.flow.hint')}</p>
		<details class="text-sm">
			<summary class="cursor-pointer text-muted-foreground">{t('home.flow.table')}</summary>
			<table class="mt-2 w-full">
				<thead>
					<tr class="text-left text-muted-foreground">
						<th class="py-1 pr-2 font-medium">{t('home.flow.from')}</th>
						<th class="py-1 pr-2 font-medium">{t('home.flow.to')}</th>
						<th class="py-1 text-right font-medium">{t('home.flow.amount')}</th>
					</tr>
				</thead>
				<tbody>
					{#each flow.links as l (`${l.source}>${l.target}`)}
						<tr class="border-t">
							<td class="py-1 pr-2">{label(nodeById.get(l.source)!)}</td>
							<td class="py-1 pr-2">{label(nodeById.get(l.target)!)}</td>
							<td class="py-1 text-right tabular-nums">{money(l.amount)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</details>
	{/if}
</HomeCard>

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
	.tint-income,
	.tint-income_other {
		fill: var(--flow-income);
		stroke: var(--flow-income);
	}
	.tint-expense,
	.tint-expense_other {
		fill: var(--flow-expense);
		stroke: var(--flow-expense);
	}
	.tint-budget {
		fill: var(--flow-budget);
		stroke: var(--flow-budget);
	}
	.tint-savings {
		fill: var(--flow-savings);
		stroke: var(--flow-savings);
	}
	.tint-deficit {
		fill: var(--flow-deficit);
		stroke: var(--flow-deficit);
	}
	.link {
		fill: none;
	}
</style>
