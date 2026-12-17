<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ForecastTotals } from '#lib/budget/scenario.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { loadPending, pendingSpending, type PendingLine } from '#lib/ledger/pending.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import type { components } from '#lib/api/schema.js';
	import HomeCard from './home-card.svelte';

	/** The month's Left to live of a scope, one hero figure per currency (smoothed, with the cash one below). */
	let { householdId, month }: { householdId?: string; month: string } = $props();

	// the personal view counts the User's part of the Shared costs; `own` is the same without it
	let totals = $state<ForecastTotals[] | null>(null);
	let own = $state<ForecastTotals[]>([]);
	let parts = $state<components['schemas']['HouseholdPart'][]>([]);
	let error = $state('');
	let pending = $state<PendingLine[]>([]);

	$effect(() => {
		const query = { month, ...(householdId ? { householdId } : {}) };
		let stale = false;
		totals = null;
		pending = [];
		void loadPending(householdId ? { householdId } : {}).then((list) => {
			if (!stale) pending = list.filter((l) => l.date.startsWith(month));
		});
		error = '';
		void request(api.GET('/budget/left-to-live', { params: { query } })).then((res) => {
			if (stale) return;
			if (res.ok) {
				own = res.data.totals;
				parts = res.data.parts ?? [];
				totals = res.data.together ?? own;
			} else error = res.message;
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
					{#if parts.length > 0}
						{@const mine = own.find((o) => o.currency === tot.currency)}
						<dl class="my-1 grid grid-cols-[1fr_auto] gap-x-3 gap-y-0.5 text-sm tabular-nums">
							<dt class="text-muted-foreground">{t('home.ltl.own')}</dt>
							<dd class="text-right">
								{formatMoney(mine ? minorOf(mine.leftToLive) : 0n, tot.currency)}
							</dd>
							{#each parts as p (p.householdId)}
								{@const part = p.totals.find((x) => x.currency === tot.currency)}
								{#if part}
									<dt class="text-muted-foreground">
										{t('home.ltl.part', {
											household:
												households.list.find((h) => h.id === p.householdId)?.name ??
												households.archived.find((h) => h.id === p.householdId)?.name ??
												''
										})}
									</dt>
									<dd class="text-right">
										{formatMoney(minorOf(part.leftToLive), tot.currency)}
									</dd>
								{/if}
							{/each}
						</dl>
					{/if}
					{#if minorOf(pendingSpending(pending, tot.currency)) > 0n}
						<p class="text-sm tabular-nums">
							{t('home.ltl.pending', {
								amount: formatMoney(minorOf(pendingSpending(pending, tot.currency)), tot.currency)
							})}
						</p>
					{/if}
					<p class="text-sm text-muted-foreground tabular-nums">
						{t('home.ltl.cash', {
							amount: formatMoney(minorOf(tot.cashLeftToLive), tot.currency)
						})}
					</p>
				</div>
			{/each}
		</div>
		{#if parts.length > 0}
			<p class="text-xs text-muted-foreground">
				{t('home.ltl.partHint')}
				{#if parts.some((p) => p.unresolved > 0)}
					{t('home.ltl.unresolved', { count: parts.reduce((n, p) => n + p.unresolved, 0) })}
				{/if}
			</p>
		{/if}
	{/if}
</HomeCard>
