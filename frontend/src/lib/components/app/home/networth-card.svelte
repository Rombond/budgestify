<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import NetworthSummary from '#lib/components/app/networth-summary.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import type { components } from '#lib/api/schema.js';
	import HomeCard from './home-card.svelte';

	/** The Net worth of the scope: the User's personal accounts, or a Household's joint ones. */
	let { householdId }: { householdId?: string } = $props();

	let netWorth = $state<components['schemas']['NetWorth'] | null>(null);
	let error = $state('');

	$effect(() => {
		const query = householdId ? { householdId } : {};
		let stale = false;
		netWorth = null;
		error = '';
		void request(api.GET('/net-worth', { params: { query } })).then((res) => {
			if (stale) return;
			if (res.ok) netWorth = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<HomeCard
	id="home-networth"
	title={t('networth.home')}
	href={resolve('/(app)/more/net-worth')}
	loading={netWorth === null}
	{error}
>
	{#if netWorth}<NetworthSummary {netWorth} />{/if}
</HomeCard>
