<script lang="ts">
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import NetworthChart from '#lib/components/app/networth-chart.svelte';
	import NetworthSummary from '#lib/components/app/networth-summary.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { pageTitle, t, type Key } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS, today } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import { HISTORY_RANGES, historyFrom, type HistoryInterval } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type NetWorth = components['schemas']['NetWorth'];

	let current = $state<NetWorth | null>(null);
	let points = $state<NetWorth[] | null>(null);
	let currentError = $state('');
	let historyError = $state('');
	let interval = $state<HistoryInterval>('month');
	let steps = $state(12);

	const household = $derived(households.selected);
	const rangeKey = (i: HistoryInterval, n: number) =>
		`networth.range.${i === 'day' ? 'd' : 'm'}${n}` as Key;

	function setInterval_(next: HistoryInterval) {
		interval = next;
		if (!HISTORY_RANGES[next].includes(steps)) steps = HISTORY_RANGES[next][0];
	}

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
		const from = historyFrom(to, interval, steps);
		let stale = false;
		points = null;
		historyError = '';
		void request(
			api.GET('/net-worth/history', { params: { query: { ...scope, from, to, interval } } })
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
				<div class="flex gap-3">
					<div class="grid gap-1">
						<Label for="nw-interval">{t('networth.interval')}</Label>
						<select
							id="nw-interval"
							class={SELECT_CLASS}
							value={interval}
							onchange={(e) => setInterval_(e.currentTarget.value as HistoryInterval)}
						>
							<option value="month">{t('networth.interval.month')}</option>
							<option value="day">{t('networth.interval.day')}</option>
						</select>
					</div>
					<div class="grid gap-1">
						<Label for="nw-range">{t('networth.range')}</Label>
						<select id="nw-range" class={SELECT_CLASS} bind:value={steps}>
							{#each HISTORY_RANGES[interval] as n (n)}
								<option value={n}>{t(rangeKey(interval, n))}</option>
							{/each}
						</select>
					</div>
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
