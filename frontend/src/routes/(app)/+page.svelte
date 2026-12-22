<script lang="ts">
	import { resolve } from '$app/paths';
	import BankBanner from '#lib/components/app/home/bank-banner.svelte';
	import OverdraftBanner from '#lib/components/app/home/overdraft-banner.svelte';
	import CashflowCard from '#lib/components/app/home/cashflow-card.svelte';
	import CapsCard from '#lib/components/app/home/caps-card.svelte';
	import DueCard from '#lib/components/app/home/due-card.svelte';
	import NetworthCard from '#lib/components/app/home/networth-card.svelte';
	import LtlCard from '#lib/components/app/home/ltl-card.svelte';
	import ReviewCard from '#lib/components/app/home/review-card.svelte';
	import RecentCard from '#lib/components/app/home/recent-card.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { today as todayNow } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	// the day follows the clock: checked every minute and when the tab comes back
	let today = $state(todayNow());
	const month = $derived(today.slice(0, 7));
	const monthLabel = $derived(
		formatDate(`${month}-01T00:00:00`, { month: 'long', year: 'numeric' })
	);
	const householdId = $derived(households.selected?.id);

	$effect(() => {
		const tick = () => {
			const d = todayNow();
			if (d !== today) today = d;
		};
		const timer = setInterval(tick, 60_000);
		const onVisible = () => {
			if (document.visibilityState === 'visible') tick();
		};
		document.addEventListener('visibilitychange', onVisible);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', onVisible);
		};
	});
</script>

<svelte:head>
	<title>{pageTitle(t('nav.home'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-end justify-between gap-3">
	<div>
		<h1 class="text-3xl font-semibold tracking-tight">
			{t('page.home.greeting', { name: data.user.displayName })}
		</h1>
		<p class="text-muted-foreground">
			{households.selected
				? t('home.scope.household', { name: households.selected.name, month: monthLabel })
				: t('home.scope.personal', { month: monthLabel })}
		</p>
	</div>
	<nav class="flex gap-2" aria-label={t('home.actions')}>
		<Button variant="outline" href={resolve('/(app)/transactions/transfer')}>
			{t('transfer.title')}
		</Button>
		<Button href={resolve('/(app)/transactions/new')}>{t('tx.new')}</Button>
	</nav>
</header>

{#if households.loaded}
	<!-- each card loads on its own, and again when the Household or the day changes -->
	<div class="mb-4 flex flex-col gap-2 empty:hidden">
		<BankBanner /><OverdraftBanner {householdId} />
	</div>
	<!-- the lists go beside the diagram when there is room: in one column, then in two -->
	<div
		class="grid grid-cols-[minmax(0,1fr)] items-start gap-4 xl:grid-cols-3 min-[106rem]:grid-cols-4"
	>
		<div class="grid grid-cols-[minmax(0,1fr)] gap-4 lg:grid-cols-2 xl:col-span-2">
			<LtlCard {householdId} {month} />
			<NetworthCard {householdId} />
			<div class="lg:col-span-2"><CashflowCard {householdId} {month} /></div>
		</div>
		<div
			class="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-2 xl:grid-cols-1 min-[106rem]:col-span-2 min-[106rem]:grid-cols-2"
		>
			<div class="flex flex-col gap-4">
				<DueCard {householdId} {today} userId={data.user.id} />
				<CapsCard {householdId} {month} userId={data.user.id} />
			</div>
			<div class="flex flex-col gap-4">
				<ReviewCard {householdId} />
				<RecentCard {householdId} />
			</div>
		</div>
	</div>
{:else}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{/if}
