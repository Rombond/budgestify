<script lang="ts">
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { monthFromParams } from '#lib/budget/month.js';
	import type { Scenario } from '#lib/budget/scenario.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	const month = $derived(monthFromParams(page.url.searchParams));
	const householdId = $derived(households.selected?.id);

	let scenarios = $state<Scenario[] | null>(null);
	let error = $state('');

	$effect(() => {
		if (!households.loaded) return;
		const hh = householdId;
		let gone = false;
		scenarios = null;
		error = '';
		void request(
			api.GET('/budget/scenarios', { params: { query: hh ? { householdId: hh } : {} } })
		).then((res) => {
			if (gone) return;
			if (res.ok) scenarios = res.data;
			else error = res.message;
		});
		return () => {
			gone = true;
		};
	});
</script>

<svelte:head>
	<title>{pageTitle(t('budget.scenarios.title'))}</title>
</svelte:head>

<!-- eslint-disable svelte/no-navigation-without-resolve -- links are resolved paths plus a ?month= query -->

<header class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<div class="flex flex-col gap-1">
		<a
			href={`${resolve('/(app)/budget')}?month=${month}`}
			class="text-sm text-muted-foreground hover:underline"
		>
			{t('budget.back')}
		</a>
		<h1 class="text-3xl font-semibold tracking-tight">{t('budget.scenarios.title')}</h1>
	</div>
	<Button href={`${resolve('/(app)/budget/scenarios/new')}?month=${month}`}>
		{t('budget.scenarios.new')}
	</Button>
</header>

<p class="mb-4 text-sm text-muted-foreground">{t('budget.scenarios.intro')}</p>

<FormError message={error} />

{#if scenarios === null}
	{#if !error}<p class="text-sm text-muted-foreground">{t('common.loading')}</p>{/if}
{:else if scenarios.length === 0}
	<p class="text-sm text-muted-foreground">{t('budget.scenarios.empty')}</p>
{:else}
	<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
		{#each scenarios as s (s.id)}
			<a
				href={`${resolve('/(app)/budget/scenarios/[scenarioId]', { scenarioId: s.id })}?month=${month}`}
				class="flex items-center gap-3 px-5 py-4 transition-colors hover:bg-muted/60"
			>
				<div class="flex min-w-0 flex-1 flex-col gap-1">
					<span class="truncate font-medium">{s.name}</span>
					<span class="text-sm text-muted-foreground">
						{t('budget.scenarios.summary', {
							removed: s.removeChargeIds.length,
							lines: s.lines.length
						})}
					</span>
				</div>
				<ChevronRightIcon class="size-4 text-muted-foreground" />
			</a>
		{/each}
	</Card.Root>
{/if}
