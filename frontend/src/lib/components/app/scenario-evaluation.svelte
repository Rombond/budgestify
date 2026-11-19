<script lang="ts">
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import LeftToLiveCard from '#lib/components/app/left-to-live-card.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { deltaFor } from '#lib/budget/scenario.js';
	import type { components } from '#lib/api/schema.js';
	import { request } from '#lib/ledger/request.js';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	type Evaluation = components['schemas']['ScenarioEvaluation'];

	/** A Scenario's month against the base plan. version: bump to evaluate again after a save. */
	let {
		scenarioId,
		month,
		cash = false,
		version = 0
	}: { scenarioId: string; month: string; cash?: boolean; version?: number } = $props();

	let result = $state<Evaluation | null>(null);
	let error = $state('');

	$effect(() => {
		const id = scenarioId;
		const m = month;
		void version;
		let gone = false;
		result = null;
		error = '';
		void request(
			api.GET('/budget/scenarios/{scenarioId}/evaluate', {
				params: { path: { scenarioId: id }, query: { month: m } }
			})
		).then((res) => {
			if (gone) return;
			if (res.ok) result = res.data;
			else error = res.message;
		});
		return () => {
			gone = true;
		};
	});

	// a currency only in the base plan has a delta but no scenario totals: show it from the delta alone
	const missing = $derived(
		result ? result.delta.filter((d) => !result!.totals.some((x) => x.currency === d.currency)) : []
	);
</script>

<FormError message={error} />
{#if result}
	{#if result.ignoredChargeIds.length > 0}
		<Alert.Root>
			<TriangleAlertIcon />
			<Alert.Description>
				{t('budget.scenario.ignored', { count: result.ignoredChargeIds.length })}
			</Alert.Description>
		</Alert.Root>
	{/if}
	{#if result.totals.length === 0 && missing.length === 0}
		<p class="text-sm text-muted-foreground">{t('budget.ltl.empty')}</p>
	{:else}
		<div class="grid gap-4 md:grid-cols-2">
			{#each result.totals as tot (tot.currency)}
				<LeftToLiveCard totals={tot} {cash} delta={deltaFor(result.delta, tot.currency)} />
			{/each}
		</div>
		{#if missing.length > 0}
			<p class="text-sm text-muted-foreground">
				{t('budget.scenario.dropped', { list: missing.map((d) => d.currency).join(', ') })}
			</p>
		{/if}
	{/if}
{:else if !error}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{/if}
