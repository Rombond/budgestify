<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ForecastTotals } from '#lib/budget/scenario.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import HomeCard from './home-card.svelte';

	/** The month's Left to live of a scope, one hero figure per currency (smoothed, with the cash one below). */
	let { householdId, month }: { householdId?: string; month: string } = $props();

	let totals = $state<ForecastTotals[] | null>(null);
	let error = $state('');

	$effect(() => {
		const query = { month, ...(householdId ? { householdId } : {}) };
		let stale = false;
		totals = null;
		error = '';
		void request(api.GET('/budget/left-to-live', { params: { query } })).then((res) => {
			if (stale) return;
			if (res.ok) totals = res.data.totals;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<HomeCard
	id="home-ltl"
	title={t('home.ltl.heading')}
	href={`${resolve('/(app)/budget')}?month=${month}`}
	loading={totals === null}
	{error}
>
	{#if totals && totals.length === 0}
		<p class="text-sm text-muted-foreground">{t('home.ltl.empty')}</p>
		<Button class="self-start" variant="outline" href={resolve('/(app)/recurring/new')}>
			{t('home.ltl.addPlan')}
		</Button>
	{:else if totals}
		<div class="grid gap-4 sm:grid-cols-2">
			{#each totals as tot (tot.currency)}
				{@const left = minorOf(tot.leftToLive)}
				<div class="flex flex-col gap-1">
					<p class="text-sm text-muted-foreground">
						{t('home.ltl.label', { currency: tot.currency })}
					</p>
					<p
						class={[
							'text-4xl font-semibold tracking-tight tabular-nums',
							left < 0n && 'text-destructive'
						]}
					>
						{formatMoney(left, tot.currency)}
					</p>
					<p class="text-sm text-muted-foreground tabular-nums">
						{t('home.ltl.cash', {
							amount: formatMoney(minorOf(tot.cashLeftToLive), tot.currency)
						})}
					</p>
				</div>
			{/each}
		</div>
	{/if}
</HomeCard>
