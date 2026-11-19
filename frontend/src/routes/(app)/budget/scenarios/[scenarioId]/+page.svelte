<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import HistoryList from '#lib/components/app/history-list.svelte';
	import MonthPicker from '#lib/components/app/month-picker.svelte';
	import ScenarioComparison from '#lib/components/app/scenario-comparison.svelte';
	import ScenarioEvaluation from '#lib/components/app/scenario-evaluation.svelte';
	import ScenarioForm from '#lib/components/app/scenario-form.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { decimalSeparator, formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { loadScopeCharges } from '#lib/budget/data.js';
	import { optionPath, type CategoryOption } from '#lib/ledger/categories.js';
	import { loadCategoryGroups } from '#lib/ledger/data.js';
	import { mostCommonCurrency } from '#lib/budget/caps.js';
	import { firstDay, monthFromParams } from '#lib/budget/month.js';
	import {
		draftFromScenario,
		type RecurringCharge,
		type Scenario,
		type ScenarioInput
	} from '#lib/budget/scenario.js';
	import { loadMembers, type AuditEntry } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';

	const month = $derived(monthFromParams(page.url.searchParams));
	const scenarioId = $derived(page.params.scenarioId ?? '');

	let scenario = $state<Scenario | null>(null);
	let charges = $state<RecurringCharge[]>([]);
	let categories = $state<CategoryOption[]>([]);
	let history = $state<AuditEntry[] | null>(null);
	let names = $state(new Map<string, string>());
	let error = $state('');
	let editing = $state(false);
	let confirming = $state(false);
	let busy = $state(false);
	let cash = $state(false);
	let version = $state(0);
	let serverCurrency = $state('');

	const household = $derived(
		scenario?.householdId ? households.list.find((h) => h.id === scenario?.householdId) : undefined
	);
	const categoryNames = $derived(new Map(categories.map((o) => [o.id, optionPath(o)])));
	// the Household's, else what the server names for a personal plan, else its charges' most used
	const currency = $derived(
		household?.referenceCurrency ||
			serverCurrency ||
			mostCommonCurrency(charges.map((c) => ({ currency: c.amount.currency }))) ||
			'EUR'
	);
	const chargeNames = $derived(new Map(charges.map((c) => [c.id, c.name])));

	// a newer load (another Scenario, or after a save) wins over a slower older one
	let generation = 0;
	async function load(id: string) {
		const g = ++generation;
		error = '';
		const res = await request(
			api.GET('/budget/scenarios/{scenarioId}', { params: { path: { scenarioId: id } } })
		);
		if (g !== generation) return;
		if (!res.ok) {
			error = res.message;
			return;
		}
		scenario = res.data;
		const hh = res.data.householdId;
		const [ch, hist, members, cats] = await Promise.all([
			loadScopeCharges({ householdId: hh, userId: res.data.ownerUserId ?? session.user?.id }),
			request(
				api.GET('/budget/scenarios/{scenarioId}/history', { params: { path: { scenarioId: id } } })
			),
			hh ? loadMembers(hh) : Promise.resolve(null),
			// a personal Scenario may use a Household's categories too
			loadCategoryGroups(
				hh
					? [{ householdId: hh, label: '' }]
					: [{ label: '' }, ...households.list.map((h) => ({ householdId: h.id, label: h.name }))]
			)
		]);
		if (g !== generation) return;
		if (ch.ok) charges = ch.data;
		else error = ch.message;
		categories = cats.flatMap((g) => g.options);
		history = hist.ok ? hist.data : [];
		names = new Map([
			...(session.user ? [[session.user.id, session.user.displayName] as const] : []),
			...(members?.ok ? members.data.map((m) => [m.userId, m.displayName] as const) : [])
		]);
	}

	$effect(() => {
		const id = scenarioId;
		scenario = null;
		charges = [];
		categories = [];
		history = null;
		editing = false;
		confirming = false;
		void load(id);
	});

	function pickMonth(m: string) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query
		void goto(`${resolve('/(app)/budget/scenarios/[scenarioId]', { scenarioId })}?month=${m}`, {
			replace: true
		});
	}

	async function save(body: ScenarioInput): Promise<string> {
		const res = await request(
			api.PUT('/budget/scenarios/{scenarioId}', { params: { path: { scenarioId } }, body })
		);
		if (!res.ok) return res.message;
		toast.success(t('budget.scenario.saved'));
		editing = false;
		version += 1;
		await load(scenarioId);
		return '';
	}

	async function remove() {
		busy = true;
		const res = await request(
			api.DELETE('/budget/scenarios/{scenarioId}', { params: { path: { scenarioId } } })
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			confirming = false;
			return;
		}
		toast.success(t('budget.scenario.deleted'));
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query
		await goto(`${resolve('/(app)/budget/scenarios')}?month=${month}`);
	}
</script>

<svelte:head>
	<title>{pageTitle(scenario?.name ?? t('budget.scenarios.title'))}</title>
</svelte:head>

<!-- eslint-disable svelte/no-navigation-without-resolve -- links are resolved paths plus a ?month= query -->

<header class="mb-6 flex flex-wrap items-end justify-between gap-3">
	<div class="flex flex-col gap-1">
		<a
			href={`${resolve('/(app)/budget/scenarios')}?month=${month}`}
			class="text-sm text-muted-foreground hover:underline"
		>
			{t('budget.scenarios.back')}
		</a>
		<h1 class="text-3xl font-semibold tracking-tight">
			{scenario?.name ?? t('budget.scenarios.title')}
		</h1>
		{#if scenario}
			<p class="text-sm text-muted-foreground">
				{household
					? t('budget.scenario.forHousehold', { name: household.name })
					: scenario.householdId
						? t('budget.scenario.household')
						: t('budget.scenario.personal')}
			</p>
		{/if}
	</div>
	<MonthPicker {month} onchange={pickMonth} />
</header>

<FormError message={error} />

{#if scenario}
	<div class="flex flex-col gap-8">
		<section class="flex flex-col gap-3" aria-labelledby="whatif-heading">
			<h2 id="whatif-heading" class="text-lg font-semibold">{t('budget.whatif.title')}</h2>
			<p class="text-sm text-muted-foreground">{t('budget.whatif.hint')}</p>
			<ScenarioComparison
				scenarioId={scenario.id}
				{month}
				{categories}
				{currency}
				oncurrency={(c) => (serverCurrency = c)}
				{version}
			/>
		</section>

		<section class="flex flex-col gap-3" aria-labelledby="eval-heading">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<h2 id="eval-heading" class="text-lg font-semibold">{t('budget.scenario.evaluation')}</h2>
				<label class="flex items-center gap-2 text-sm">
					<input type="checkbox" bind:checked={cash} />
					{t('budget.ltl.cash')}
				</label>
			</div>
			<p class="text-sm text-muted-foreground">{t('budget.scenario.evaluationHint')}</p>
			<ScenarioEvaluation scenarioId={scenario.id} {month} {cash} {version} />
		</section>

		<section class="flex flex-col gap-3" aria-labelledby="def-heading">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<h2 id="def-heading" class="text-lg font-semibold">{t('budget.scenario.definition')}</h2>
				{#if !editing && !confirming}
					<div class="flex gap-2">
						<Button
							variant="outline"
							onclick={() => {
								editing = true;
								confirming = false;
							}}
						>
							{t('budget.scenario.edit')}
						</Button>
						<Button variant="destructive" onclick={() => (confirming = true)}>
							{t('budget.scenario.delete')}
						</Button>
					</div>
				{/if}
			</div>
			{#if confirming}
				<Card.Root class="rounded-2xl border-none shadow-sm">
					<Card.Content class="flex flex-wrap items-center gap-3">
						<p class="flex-1 text-sm">{t('budget.scenario.confirmDelete')}</p>
						<Button variant="destructive" disabled={busy} onclick={remove}>
							{t('budget.scenario.delete')}
						</Button>
						<Button variant="ghost" onclick={() => (confirming = false)}>
							{t('common.cancel')}
						</Button>
					</Card.Content>
				</Card.Root>
			{/if}
			{#if editing}
				<Card.Root class="rounded-2xl border-none shadow-sm">
					<Card.Content class="flex flex-col gap-4">
						<ScenarioForm
							initial={draftFromScenario(scenario, decimalSeparator())}
							{charges}
							{categories}
							{currency}
							start={firstDay(month)}
							submitLabel={t('common.save')}
							onsubmit={save}
						/>
						<Button variant="ghost" class="self-start" onclick={() => (editing = false)}>
							{t('common.cancel')}
						</Button>
					</Card.Content>
				</Card.Root>
			{:else}
				<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
					{#if scenario.removeChargeIds.length === 0 && scenario.lines.length === 0 && scenario.categories.length === 0}
						<p class="px-5 py-4 text-sm text-muted-foreground">{t('budget.scenario.noChanges')}</p>
					{/if}
					{#each scenario.removeChargeIds as id (id)}
						<div class="flex items-center gap-3 px-5 py-3 text-sm">
							<span class="flex-1">
								{t('budget.scenario.removes', {
									name: chargeNames.get(id) ?? t('budget.scenario.goneCharge')
								})}
							</span>
						</div>
					{/each}
					{#each scenario.lines as l (l.id)}
						<div class="flex items-center gap-3 px-5 py-3 text-sm">
							<span class="flex flex-1 flex-col">
								<span class="font-medium">{l.name}</span>
								<span class="text-muted-foreground">
									{l.chargeId
										? t('budget.scenario.replacing', {
												name: chargeNames.get(l.chargeId) ?? t('budget.scenario.goneCharge')
											})
										: t('budget.scenario.newLine')}
									· {t('budget.scenario.everyN', {
										count: l.schedule.every,
										unit: l.schedule.unit
									})}
								</span>
							</span>
							<span
								class={[
									'tabular-nums',
									l.kind === 'income' ? 'text-emerald-600 dark:text-emerald-400' : ''
								]}
							>
								{l.kind === 'income' ? '+' : '−'}{formatMoney(minorOf(l.amount), l.amount.currency)}
							</span>
						</div>
					{/each}
					{#each scenario.categories as c (c.categoryId + c.amount.currency)}
						<div class="flex items-center gap-3 px-5 py-3 text-sm">
							<span class="flex-1">
								{t('budget.scenario.setsCategory', {
									name: categoryNames.get(c.categoryId) ?? t('budget.whatif.unknownCategory')
								})}
							</span>
							<span class="tabular-nums">{formatMoney(minorOf(c.amount), c.amount.currency)}</span>
						</div>
					{/each}
				</Card.Root>
			{/if}
		</section>

		<section class="flex flex-col gap-3" aria-labelledby="hist-heading">
			<h2 id="hist-heading" class="text-lg font-semibold">{t('budget.scenario.history')}</h2>
			{#if history}
				<HistoryList entries={history} {names} />
			{:else}
				<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
			{/if}
		</section>
	</div>
{:else if !error}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{/if}
