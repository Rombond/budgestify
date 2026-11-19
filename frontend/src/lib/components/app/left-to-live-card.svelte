<script lang="ts">
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDelta, signOf, type ForecastTotals } from '#lib/budget/scenario.js';
	import { minorOf } from '#lib/ledger/money.js';

	/**
	 * One currency's month. cash: the Due items of the month instead of the Monthly-equivalent amounts. delta:
	 * the difference from the base plan, shown next to each figure (a Scenario's evaluation).
	 */
	let {
		totals,
		cash = false,
		delta
	}: { totals: ForecastTotals; cash?: boolean; delta?: ForecastTotals } = $props();

	const currency = $derived(totals.currency);
	const left = $derived(minorOf(cash ? totals.cashLeftToLive : totals.leftToLive));
	// charges and spending are positive amounts subtracted from income: a rise is bad news
	const rows = $derived([
		{
			key: 'income',
			label: t('budget.ltl.income'),
			value: cash ? totals.cashIncome : totals.income,
			d: cash ? delta?.cashIncome : delta?.income,
			invert: false
		},
		{
			key: 'charges',
			label: t('budget.ltl.charges'),
			value: cash ? totals.cashCharges : totals.charges,
			d: cash ? delta?.cashCharges : delta?.charges,
			invert: true
		},
		{
			key: 'spent',
			label: t('budget.ltl.spentOutside'),
			value: totals.spentOutsideCharges,
			d: delta?.spentOutsideCharges,
			invert: true
		}
	]);
	const leftDelta = $derived(delta ? (cash ? delta.cashLeftToLive : delta.leftToLive) : undefined);

	const money = (m: bigint) => formatMoney(m, currency);
</script>

{#snippet deltaText(d: ForecastTotals['income'] | undefined, invert = false)}
	{#if d}
		{@const m = minorOf(d)}
		{@const tone = signOf(invert ? -m : m)}
		<span
			class={[
				'text-xs tabular-nums',
				tone === 'negative' && 'text-destructive',
				tone === 'positive' && 'text-emerald-600 dark:text-emerald-400',
				tone === 'zero' && 'text-muted-foreground'
			]}
		>
			{t('budget.delta', { amount: formatDelta(m, money) })}
		</span>
	{/if}
{/snippet}

<Card.Root class="gap-4 rounded-2xl border-none shadow-sm">
	<Card.Header>
		<Card.Description>
			{cash ? t('budget.ltl.titleCash') : t('budget.ltl.title')} · {currency}
		</Card.Description>
		<Card.Title
			class={[
				'text-4xl font-semibold tracking-tight tabular-nums',
				left < 0n && 'text-destructive'
			]}
		>
			{money(left)}
		</Card.Title>
		{#if left < 0n}
			<p class="text-sm text-destructive">{t('budget.ltl.negative')}</p>
		{/if}
		{@render deltaText(leftDelta)}
	</Card.Header>
	<Card.Content>
		<dl class="grid grid-cols-[1fr_auto] gap-x-4 gap-y-2 text-sm">
			{#each rows as r (r.key)}
				<dt class="text-muted-foreground">{r.label}</dt>
				<dd class="flex flex-col items-end tabular-nums">
					<span>{money(minorOf(r.value))}</span>
					{@render deltaText(r.d, r.invert)}
				</dd>
			{/each}
		</dl>
	</Card.Content>
</Card.Root>
