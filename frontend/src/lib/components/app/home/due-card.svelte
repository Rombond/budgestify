<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { Badge, type BadgeVariant } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { loadScopeCharges } from '#lib/budget/data.js';
	import { nextDueItems, overdueLookback, upcomingWindow } from '#lib/home/dashboard.js';
	import { minorOf } from '#lib/ledger/money.js';
	import type { DueItem, DueState } from '#lib/ledger/recurring.js';
	import { request } from '#lib/ledger/request.js';
	import HomeCard from './home-card.svelte';

	/** The overdue Due items of a scope, then the next ones from today (YYYY-MM-DD), with how many are overdue. */
	let { householdId, today, userId }: { householdId?: string; today: string; userId?: string } =
		$props();

	const STATE_VARIANT: Record<DueState, BadgeVariant> = {
		upcoming: 'outline',
		due: 'default',
		overdue: 'destructive',
		matched: 'secondary',
		skipped: 'ghost'
	};

	let items = $state<DueItem[] | null>(null);
	// the overdue lookback; null when it failed (the badge is then hidden)
	let past = $state<DueItem[] | null>(null);
	// whether the scope has any Recurring charge, to offer adding one
	let hasCharges = $state(true);
	let error = $state('');
	const view = $derived(nextDueItems(items ?? [], past));

	$effect(() => {
		const scope = householdId ? { householdId } : {};
		const list = (w: { from: string; to: string }) =>
			request(api.GET('/due-items', { params: { query: { ...w, ...scope } } }));
		let stale = false;
		items = null;
		past = null;
		error = '';
		void Promise.all([
			list(upcomingWindow(today)),
			list(overdueLookback(today)),
			loadScopeCharges({ householdId, userId })
		]).then(([cur, old, charges]) => {
			if (stale) return;
			past = old.ok ? old.data : null;
			hasCharges = !charges.ok || charges.data.length > 0;
			if (cur.ok) items = cur.data;
			else error = cur.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

{#snippet overdueBadge()}
	{#if view.overdue}
		<Badge variant="destructive">{t('home.due.overdue', { count: view.overdue })}</Badge>
	{/if}
{/snippet}

<HomeCard
	id="home-due"
	title={t('home.due.heading')}
	href={resolve('/(app)/recurring/upcoming')}
	loading={items === null}
	{error}
	badge={overdueBadge}
>
	{#if view.items.length === 0 && !hasCharges}
		<p class="text-sm text-muted-foreground">{t('home.due.noCharges')}</p>
		<Button class="self-start" variant="outline" href={resolve('/(app)/recurring/new')}>
			{t('home.due.addCharge')}
		</Button>
	{:else if view.items.length === 0}
		<p class="text-sm text-muted-foreground">{t('home.due.empty')}</p>
	{:else}
		<ul class="flex flex-col divide-y">
			{#each view.items as it (`${it.chargeId}/${it.date}`)}
				<li class="flex items-center justify-between gap-3 py-2">
					<div class="flex min-w-0 flex-col">
						<span class="truncate font-medium">{it.chargeName}</span>
						<span class="text-sm text-muted-foreground">{formatDate(`${it.date}T00:00:00`)}</span>
					</div>
					<div class="flex shrink-0 items-center gap-2">
						<Badge variant={STATE_VARIANT[it.state]}>{t(`due.state.${it.state}`)}</Badge>
						<span class="tabular-nums">{formatMoney(minorOf(it.amount), it.amount.currency)}</span>
					</div>
				</li>
			{/each}
		</ul>
	{/if}
</HomeCard>
