<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import ScenarioForm from '#lib/components/app/scenario-form.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { loadScopeCharges } from '#lib/budget/data.js';
	import { loadCategoryGroups } from '#lib/ledger/data.js';
	import { mostCommonCurrency } from '#lib/budget/caps.js';
	import type { CategoryOption } from '#lib/ledger/categories.js';
	import { firstDay, monthFromParams } from '#lib/budget/month.js';
	import type { RecurringCharge, ScenarioInput } from '#lib/budget/scenario.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';

	const month = $derived(monthFromParams(page.url.searchParams));
	const household = $derived(households.selected);

	let charges = $state<RecurringCharge[] | null>(null);
	let categories = $state<CategoryOption[]>([]);
	let error = $state('');

	$effect(() => {
		if (!households.loaded) return;
		const scope = { householdId: household?.id, userId: session.user?.id };
		let gone = false;
		charges = null;
		error = '';
		void loadScopeCharges(scope).then((res) => {
			if (gone) return;
			if (res.ok) charges = res.data;
			else error = res.message;
		});
		void loadCategoryGroups(
			scope.householdId
				? [{ householdId: scope.householdId, label: '' }]
				: [{ label: '' }, ...households.list.map((h) => ({ householdId: h.id, label: h.name }))]
		).then((groups) => {
			if (!gone) categories = groups.flatMap((g) => g.options);
		});
		return () => {
			gone = true;
		};
	});

	async function create(body: ScenarioInput): Promise<string> {
		const res = await request(api.POST('/budget/scenarios', { body }));
		if (!res.ok)
			return res.status === 409 && res.code === 'conflict'
				? t('budget.scenario.error.limit')
				: res.message;
		toast.success(t('budget.scenario.created'));
		await goto(
			// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query
			`${resolve('/(app)/budget/scenarios/[scenarioId]', { scenarioId: res.data.id })}?month=${month}`
		);
		return '';
	}
</script>

<svelte:head>
	<title>{pageTitle(t('budget.scenarios.new'))}</title>
</svelte:head>

<!-- eslint-disable svelte/no-navigation-without-resolve -- links are resolved paths plus a ?month= query -->

<header class="mb-6 flex flex-col gap-1">
	<a
		href={`${resolve('/(app)/budget/scenarios')}?month=${month}`}
		class="text-sm text-muted-foreground hover:underline"
	>
		{t('budget.scenarios.back')}
	</a>
	<h1 class="text-3xl font-semibold tracking-tight">{t('budget.scenarios.new')}</h1>
	<p class="text-sm text-muted-foreground">
		{household
			? t('budget.scenario.forHousehold', { name: household.name })
			: t('budget.scenario.personal')}
	</p>
</header>

<FormError message={error} />

{#if !households.loaded}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{:else if charges}
	{#key household?.id}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Content>
				<ScenarioForm
					initial={{ name: '', removeChargeIds: [], lines: [], categories: [] }}
					{charges}
					{categories}
					householdId={household?.id}
					currency={household?.referenceCurrency ??
						mostCommonCurrency((charges ?? []).map((c) => ({ currency: c.amount.currency }))) ??
						'EUR'}
					start={firstDay(month)}
					submitLabel={t('budget.scenario.create')}
					onsubmit={create}
				/>
			</Card.Content>
		</Card.Root>
	{/key}
{:else if !error}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{/if}
