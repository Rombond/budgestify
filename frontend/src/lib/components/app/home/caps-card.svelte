<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { categoryNames, type CapReport } from '#lib/budget/caps.js';
	import { capsAtRisk } from '#lib/home/dashboard.js';
	import { loadMembers } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	import HomeCard from './home-card.svelte';

	/** The month's Caps over or near their limit, and how many coherence alerts the tree has. */
	let { householdId, month, userId }: { householdId?: string; month: string; userId?: string } =
		$props();

	// Household admins set a Household's Caps; a personal tree is its owner's
	let canEdit = $state(false);

	let report = $state<CapReport | null>(null);
	let names = $state(new Map<string, string>());
	let error = $state('');
	const atRisk = $derived(report ? capsAtRisk(report.statuses) : []);

	$effect(() => {
		const scope = householdId ? { householdId } : {};
		let stale = false;
		report = null;
		error = '';
		canEdit = !householdId;
		if (householdId && userId)
			void loadMembers(householdId).then((res) => {
				if (!stale && res.ok)
					canEdit = res.data.some((m) => m.userId === userId && m.role === 'admin');
			});
		void Promise.all([
			request(api.GET('/budget/caps', { params: { query: { month, ...scope } } })),
			request(api.GET('/categories', { params: { query: scope } }))
		]).then(([caps, cats]) => {
			if (stale) return;
			// without the tree the Caps are still listed, by a placeholder name
			names = cats.ok ? categoryNames(cats.data) : new Map();
			if (caps.ok) report = caps.data;
			else error = caps.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

{#snippet alertBadge()}
	{#if report && report.alerts.length > 0}
		<Badge variant="secondary">{t('home.caps.alerts', { count: report.alerts.length })}</Badge>
	{/if}
{/snippet}

<HomeCard
	id="home-caps"
	title={t('home.caps.heading')}
	href={`${resolve('/(app)/budget')}?month=${month}`}
	loading={report === null}
	{error}
	badge={alertBadge}
>
	{#if report && report.caps.length === 0}
		<p class="text-sm text-muted-foreground">
			{canEdit ? t('home.caps.empty') : t('home.caps.emptyReadOnly')}
		</p>
		{#if canEdit}
			<Button
				class="self-start"
				variant="outline"
				href={`${resolve('/(app)/budget')}?month=${month}`}
			>
				{t('home.caps.setCap')}
			</Button>
		{/if}
	{:else if atRisk.length === 0}
		<p class="text-sm text-muted-foreground">{t('home.caps.none')}</p>
	{:else}
		<ul class="flex flex-col gap-3">
			{#each atRisk as c (c.status.categoryId)}
				{@const name = names.get(c.status.categoryId) ?? t('history.unknown')}
				{@const percent = c.percent}
				<li class="flex flex-col gap-1">
					<div class="flex items-center justify-between gap-3 text-sm">
						<span class="truncate font-medium">{name}</span>
						<span class={['tabular-nums', c.over && 'text-destructive']}>
							{t('budget.caps.spentOf', {
								spent: formatMoney(minorOf(c.status.spent), c.status.spent.currency),
								cap: formatMoney(minorOf(c.status.cap), c.status.cap.currency)
							})}
						</span>
					</div>
					<div
						class="h-2 overflow-hidden rounded-full bg-muted"
						role="progressbar"
						aria-label={t('budget.caps.progress', { name })}
						aria-valuemin={0}
						aria-valuemax={100}
						aria-valuenow={Math.min(percent, 100)}
						aria-valuetext={c.over ? t('budget.caps.over') : t('home.caps.used', { percent })}
					>
						<div
							class={['h-full rounded-full', c.over ? 'bg-destructive' : 'bg-amber-500']}
							style:width={`${Math.min(percent, 100)}%`}
						></div>
					</div>
				</li>
			{/each}
		</ul>
	{/if}
</HomeCard>
