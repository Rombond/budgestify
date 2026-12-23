<script lang="ts">
	import { loadCashflow, type CashflowData } from '#lib/budget/cashflow-load.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { resolve } from '$app/paths';
	import CashflowChart from '../cashflow-chart.svelte';
	import HomeCard from './home-card.svelte';

	/** The month's Cashflow of a scope; "see all" opens the Cashflow screen on the same month. */
	let { householdId, month }: { householdId?: string; month: string } = $props();

	let data = $state<CashflowData | null>(null);
	let error = $state('');

	$effect(() => {
		// a personal tree reads the categories of every Household: reload when they are known
		void households.list;
		let stale = false;
		data = null;
		error = '';
		void loadCashflow(month, householdId, true).then((res) => {
			if (stale) return;
			if (res.ok) data = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<HomeCard
	id="home-flow"
	title={t('home.flow.heading')}
	href={`${resolve('/(app)/cashflow')}?month=${month}`}
	loading={data === null}
	{error}
>
	{#if data}
		<CashflowChart flow={data.flow} names={data.names} {month} {householdId} summary />
	{/if}
</HomeCard>
