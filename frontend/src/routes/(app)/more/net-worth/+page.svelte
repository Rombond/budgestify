<script lang="ts">
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import NetworthChart from '#lib/components/app/networth-chart.svelte';
	import NetworthSummary from '#lib/components/app/networth-summary.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t, type Key } from '#lib/i18n/index.svelte.js';
	import { today } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import { HISTORY_PERIODS, historyFrom } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type NetWorth = components['schemas']['NetWorth'];

	let current = $state<NetWorth | null>(null);
	let points = $state<NetWorth[] | null>(null);
	let currentError = $state('');
	let historyError = $state('');
	let periodKey = $state<(typeof HISTORY_PERIODS)[number]['key']>('1y');

	const household = $derived(households.selected);
	const period = $derived(HISTORY_PERIODS.find((p) => p.key === periodKey) ?? HISTORY_PERIODS[2]);

	// the figure follows the scope only
	$effect(() => {
		if (!households.loaded) return;
		const scope = household ? { householdId: household.id } : {};
		let stale = false;
		current = null;
		currentError = '';
		void request(api.GET('/net-worth', { params: { query: scope } })).then((res) => {
			if (stale) return;
			if (res.ok) current = res.data;
			else currentError = res.message;
		});
		return () => {
			stale = true;
		};
	});

	// the history follows the scope, the interval and the period
	$effect(() => {
		if (!households.loaded) return;
		const scope = household ? { householdId: household.id } : {};
		const to = today();
		const { interval, steps, all } = period;
		const range = all ? { all: true } : { from: historyFrom(to, interval, steps) };
		let stale = false;
		points = null;
		historyError = '';
		void request(
			api.GET('/net-worth/history', { params: { query: { ...scope, ...range, to, interval } } })
		).then((res) => {
			if (stale) return;
			if (res.ok) points = res.data;
			else historyError = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<svelte:head>
	<title>{pageTitle(t('networth.title'))}</title>
</svelte:head>

<h1 class="mb-2 text-3xl font-semibold tracking-tight">{t('networth.title')}</h1>
{#if current}
	<p class="mb-6 text-sm text-muted-foreground">
		{household
			? t('networth.scope.household', { name: household.name, currency: current.currency })
			: t('networth.scope.personal', { currency: current.currency })}
	</p>
{/if}
<FormError message={currentError} />
{#if !households.loaded || (!current && !currentError)}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}

<div class="flex flex-col gap-6">
	{#if current}
		<Card.Root class="gap-4 rounded-2xl border-none p-5 shadow-sm">
			<NetworthSummary netWorth={current} />
		</Card.Root>
	{/if}
	{#if households.loaded}
		<Card.Root class="gap-4 rounded-2xl border-none p-5 shadow-sm">
			<div class="flex flex-wrap items-end justify-between gap-3">
				<h2 class="text-lg font-semibold">{t('networth.history')}</h2>
				<div class="flex gap-1" role="group" aria-label={t('networth.range')}>
					{#each HISTORY_PERIODS as p (p.key)}
						<Button
							size="sm"
							variant={p.key === periodKey ? 'default' : 'outline'}
							aria-pressed={p.key === periodKey}
							onclick={() => (periodKey = p.key)}
						>
							{t(`networth.period.${p.key}` as Key)}
						</Button>
					{/each}
				</div>
			</div>
			<FormError message={historyError} />
			{#if points}
				<NetworthChart {points} />
			{:else if !historyError}
				<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
			{/if}
		</Card.Root>
	{/if}
	<p class="text-xs text-muted-foreground">{t('networth.hint')}</p>
</div>
