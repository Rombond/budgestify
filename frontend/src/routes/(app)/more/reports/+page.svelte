<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { categoryNames } from '#lib/budget/caps.js';
	import { monthOf, validMonth } from '#lib/budget/month.js';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t, type Key } from '#lib/i18n/index.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { formatRatio } from '#lib/portfolio/format.js';
	import {
		lastMonths,
		sumMemberSavings,
		sumMinor,
		sumPlan,
		sumSpending,
		validRange
	} from '#lib/reports/aggregate.js';
	import type { components } from '#lib/api/schema.js';

	type Spending = components['schemas']['SpendingReport'];
	type Plan = components['schemas']['PlannedVsActualReport'];
	type Savings = components['schemas']['SavingsReport'];
	type Rate = components['schemas']['SavingsRateReport'];

	const TABS = ['spending', 'plan', 'savings', 'rate'] as const;
	type Tab = (typeof TABS)[number];

	const initial = lastMonths(monthOf(), 6);
	let tab = $state<Tab>('spending');
	let from = $state(initial.from);
	let to = $state(initial.to);
	let error = $state('');
	let loading = $state(false);
	let names = $state(new Map<string, string>());
	let spending = $state<Spending | null>(null);
	let plan = $state<Plan | null>(null);
	let savings = $state<Savings | null>(null);
	let rate = $state<Rate | null>(null);

	const household = $derived(households.selected);
	const rangeOk = $derived(validMonth(from) && validMonth(to) && validRange(from, to));

	$effect(() => {
		const hh = household?.id;
		if (!hh) return;
		let stale = false;
		void request(api.GET('/categories', { params: { query: { householdId: hh } } })).then((res) => {
			if (!stale && res.ok) names = categoryNames(res.data);
		});
		return () => {
			stale = true;
		};
	});

	$effect(() => {
		const hh = household?.id;
		const [active, f, tt] = [tab, from, to];
		spending = plan = savings = rate = null;
		error = '';
		loading = false;
		if (!hh || !validMonth(f) || !validMonth(tt) || !validRange(f, tt)) return;
		const query = { householdId: hh, from: f, to: tt };
		let stale = false;
		loading = true;
		const done = <T,>(res: Awaited<ReturnType<typeof request<T>>>, set: (d: T) => void) => {
			if (stale) return;
			loading = false;
			if (res.ok) set(res.data);
			else error = res.message;
		};
		if (active === 'spending')
			void request(api.GET('/reports/spending-by-category', { params: { query } })).then((r) =>
				done(r, (d) => (spending = d))
			);
		else if (active === 'plan')
			void request(api.GET('/reports/planned-vs-actual', { params: { query } })).then((r) =>
				done(r, (d) => (plan = d))
			);
		else if (active === 'savings')
			void request(api.GET('/reports/savings', { params: { query } })).then((r) =>
				done(r, (d) => (savings = d))
			);
		else
			void request(api.GET('/reports/savings-rate', { params: { query } })).then((r) =>
				done(r, (d) => (rate = d))
			);
		return () => {
			stale = true;
		};
	});

	/** Arrow keys, Home and End move between the tabs (roving tabindex). */
	function tabKeys(e: KeyboardEvent) {
		const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
		const i = TABS.indexOf(tab);
		let next: number | undefined;
		if (step) next = (i + step + TABS.length) % TABS.length;
		else if (e.key === 'Home') next = 0;
		else if (e.key === 'End') next = TABS.length - 1;
		if (next === undefined) return;
		e.preventDefault();
		tab = TABS[next];
		document.getElementById(`rep-tab-${tab}`)?.focus();
	}

	const monthLabel = (m: string) =>
		formatDate(`${m}-01T00:00:00`, { month: 'short', year: 'numeric' });
	const label = (id?: string) =>
		id ? (names.get(id) ?? t('history.unknown')) : t('reports.uncategorised');
	const cur = $derived(spending?.currency ?? plan?.currency ?? savings?.currency ?? '');
	const money = (minor: bigint) => formatMoney(minor, cur);
	const sign = (minor: bigint) => (minor < 0n ? 'text-destructive' : '');
	const cell = (m: Money) => formatMoney(minorOf(m), m.currency);

	const spendRows = $derived(spending ? sumSpending(spending.months) : []);
	const planRows = $derived(plan ? sumPlan(plan.months) : []);
	const memberRows = $derived(savings ? sumMemberSavings(savings.months) : []);
	const skipped = $derived(
		(spending?.unconverted.length ?? 0) +
			(plan?.unconverted.length ?? 0) +
			(savings?.unconverted.length ?? 0)
	);
	const unattributed = $derived(savings?.unattributed.length ?? 0);
</script>

<svelte:head>
	<title>{pageTitle(t('reports.title'))}</title>
</svelte:head>

{#snippet th(text: string, right = true)}
	<th class="py-2 pr-3 font-medium {right ? 'text-right' : ''}">{text}</th>
{/snippet}

<h1 class="mb-2 text-3xl font-semibold tracking-tight">{t('reports.title')}</h1>

{#if !households.loaded}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{:else if !household}
	<p class="text-sm text-muted-foreground">
		{t('reports.noHousehold')}
		<a
			class="text-primary underline-offset-4 hover:underline"
			href={resolve('/(app)/more/households')}
		>
			{t('households.title')}
		</a>
	</p>
{:else}
	<p class="mb-6 text-sm text-muted-foreground">
		{t('reports.scope', { name: household.name, currency: household.referenceCurrency })}
	</p>

	<div class="mb-4 flex flex-wrap items-end gap-3">
		{#each [{ id: 'rep-from', text: 'reports.from', get: () => from, set: (v: string) => (from = v) }, { id: 'rep-to', text: 'reports.to', get: () => to, set: (v: string) => (to = v) }] as f (f.id)}
			<div class="grid gap-1">
				<Label for={f.id}>{t(f.text as Key)}</Label>
				<input
					id={f.id}
					type="month"
					min="1900-01"
					max="2200-12"
					class="h-9 rounded-md border border-input bg-transparent px-2.5 text-sm shadow-xs dark:bg-input/30"
					value={f.get()}
					onchange={(e) => f.set(e.currentTarget.value)}
				/>
			</div>
		{/each}
	</div>
	{#if !rangeOk}
		<FormError message={t('reports.error.range')} />
	{/if}

	<div role="tablist" aria-label={t('reports.tabs')} class="mb-6 flex flex-wrap gap-2">
		{#each TABS as id (id)}
			<Button
				role="tab"
				id={`rep-tab-${id}`}
				aria-controls="rep-panel"
				aria-selected={tab === id}
				tabindex={tab === id ? 0 : -1}
				variant={tab === id ? 'default' : 'outline'}
				size="sm"
				onclick={() => (tab = id)}
				onkeydown={tabKeys}
			>
				{t(`reports.tab.${id}` as Key)}
			</Button>
		{/each}
	</div>

	<FormError message={error} />
	{#if loading}
		<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
	{/if}

	<div
		role="tabpanel"
		id="rep-panel"
		aria-labelledby={`rep-tab-${tab}`}
		class={[
			'flex flex-col gap-8',
			tab !== 'rate' && 'xl:block xl:columns-2 xl:gap-10 xl:[&>*]:mb-8 xl:[&>*]:break-inside-avoid'
		]}
	>
		{#if spending}
			{#each ['expense', 'income'] as kind (kind)}
				{@const rows = spendRows.filter((r) => r.kind === kind)}
				<section class="space-y-2">
					<h2 class="px-1 text-lg font-semibold">
						{t(`reports.section.${kind}` as Key)}
					</h2>
					{#if rows.length === 0}
						<p class="px-1 text-sm text-muted-foreground">{t('reports.empty')}</p>
					{:else}
						<div class="overflow-x-auto">
							<table class="w-full text-sm">
								<thead>
									<tr class="text-left text-muted-foreground">
										{@render th(t('reports.col.category'), false)}
										{@render th(t('reports.col.own'))}
										{@render th(t('reports.col.total'))}
									</tr>
								</thead>
								<tbody>
									{#each rows as r (r.categoryId ?? 'none')}
										<tr class="border-t tabular-nums">
											<td class="py-2 pr-3">
												<span class="flex items-center gap-2.5">
													<CategoryIcon categoryId={r.categoryId} size="xs" />{label(r.categoryId)}
												</span>
											</td>
											<td class="py-2 pr-3 text-right">{money(r.own)}</td>
											<td class="py-2 pr-3 text-right font-medium">{money(r.total)}</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
				</section>
			{/each}
			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">
					{t('reports.section.months')}
				</h2>
				<div class="overflow-x-auto">
					<table class="w-full text-sm">
						<thead>
							<tr class="text-left text-muted-foreground">
								{@render th(t('reports.col.month'), false)}
								{@render th(t('reports.col.income'))}
								{@render th(t('reports.col.expenses'))}
							</tr>
						</thead>
						<tbody>
							{#each spending.months as m (m.month)}
								<tr class="border-t tabular-nums">
									<td class="py-2 pr-3">{monthLabel(m.month)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.income)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.expenses)}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</section>
		{:else if plan}
			{#each ['expense', 'income'] as kind (kind)}
				{@const rows = planRows.filter((r) => r.kind === kind)}
				<section class="space-y-2">
					<h2 class="px-1 text-lg font-semibold">
						{t(`reports.section.${kind}` as Key)}
					</h2>
					{#if rows.length === 0}
						<p class="px-1 text-sm text-muted-foreground">{t('reports.empty')}</p>
					{:else}
						<div class="overflow-x-auto">
							<table class="w-full text-sm">
								<thead>
									<tr class="text-left text-muted-foreground">
										{@render th(t('reports.col.category'), false)}
										{@render th(t('reports.col.planned'))}
										{@render th(t('reports.col.actual'))}
										{@render th(t('reports.col.diff'))}
									</tr>
								</thead>
								<tbody>
									{#each rows as r (r.categoryId ?? 'none')}
										{@const diff = kind === 'expense' ? r.planned - r.actual : r.actual - r.planned}
										<tr class="border-t tabular-nums">
											<td class="py-2 pr-3">
												<span class="flex items-center gap-2.5">
													<CategoryIcon categoryId={r.categoryId} size="xs" />{label(r.categoryId)}
												</span>
											</td>
											<td class="py-2 pr-3 text-right">{money(r.planned)}</td>
											<td class="py-2 pr-3 text-right">{money(r.actual)}</td>
											<td class="py-2 pr-3 text-right {sign(diff)}">{money(diff)}</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
				</section>
			{/each}
			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">
					{t('reports.section.months')}
				</h2>
				<div class="overflow-x-auto">
					<table class="w-full text-sm">
						<thead>
							<tr class="text-left text-muted-foreground">
								{@render th(t('reports.col.month'), false)}
								{@render th(`${t('reports.col.income')} (${t('reports.col.planned')})`)}
								{@render th(`${t('reports.col.income')} (${t('reports.col.actual')})`)}
								{@render th(`${t('reports.col.expenses')} (${t('reports.col.planned')})`)}
								{@render th(`${t('reports.col.expenses')} (${t('reports.col.actual')})`)}
							</tr>
						</thead>
						<tbody>
							{#each plan.months as m (m.month)}
								<tr class="border-t tabular-nums">
									<td class="py-2 pr-3">{monthLabel(m.month)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.plannedIncome)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.actualIncome)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.plannedExpenses)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.actualExpenses)}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</section>
		{:else if savings}
			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">
					{t('reports.section.months')}
				</h2>
				<div class="overflow-x-auto">
					<table class="w-full text-sm">
						<thead>
							<tr class="text-left text-muted-foreground">
								{@render th(t('reports.col.month'), false)}
								{@render th(t('reports.col.income'))}
								{@render th(t('reports.col.expenses'))}
								{@render th(t('reports.col.savings'))}
							</tr>
						</thead>
						<tbody>
							{#each savings.months as m (m.month)}
								<tr class="border-t tabular-nums">
									<td class="py-2 pr-3">{monthLabel(m.month)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.household.income)}</td>
									<td class="py-2 pr-3 text-right">{cell(m.household.expenses)}</td>
									<td class="py-2 pr-3 text-right font-medium {sign(minorOf(m.household.savings))}">
										{cell(m.household.savings)}
									</td>
								</tr>
							{/each}
						</tbody>
						<tfoot>
							<tr class="border-t font-medium tabular-nums">
								<td class="py-2 pr-3">{t('invest.totals')}</td>
								<td class="py-2 pr-3 text-right">
									{money(sumMinor(savings.months.map((m) => m.household.income)))}
								</td>
								<td class="py-2 pr-3 text-right">
									{money(sumMinor(savings.months.map((m) => m.household.expenses)))}
								</td>
								<td class="py-2 pr-3 text-right">
									{money(sumMinor(savings.months.map((m) => m.household.savings)))}
								</td>
							</tr>
						</tfoot>
					</table>
				</div>
			</section>
			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">
					{t('reports.section.members')}
				</h2>
				<div class="overflow-x-auto">
					<table class="w-full text-sm">
						<tbody>
							{#each memberRows as m (m.memberId)}
								<tr class="border-t tabular-nums first:border-t-0">
									<td class="py-2 pr-3">{m.name}</td>
									<td class="py-2 pr-3 text-right font-medium {sign(m.savings)}">
										{money(m.savings)}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
				<p class="px-1 text-xs text-muted-foreground">{t('reports.personal')}</p>
			</section>
		{:else if rate}
			{@const members = rate.months
				.flatMap((m) => m.members)
				.filter((m, i, all) => all.findIndex((x) => x.memberId === m.memberId) === i)}
			<div class="overflow-x-auto">
				<table class="w-full text-sm">
					<thead>
						<tr class="text-left text-muted-foreground">
							{@render th(t('reports.col.month'), false)}
							{@render th(t('reports.col.household'))}
							{#each members as m (m.memberId)}
								{@render th(m.name)}
							{/each}
						</tr>
					</thead>
					<tbody>
						{#each rate.months as m (m.month)}
							<tr class="border-t tabular-nums">
								<td class="py-2 pr-3">{monthLabel(m.month)}</td>
								<td
									class="py-2 pr-3 text-right font-medium {Number(m.rate ?? 0) < 0
										? 'text-destructive'
										: ''}"
								>
									{formatRatio(m.rate) || t('reports.rate.none')}
								</td>
								{#each members as mem (mem.memberId)}
									{@const r = m.members.find((x) => x.memberId === mem.memberId)?.rate}
									<td class="py-2 pr-3 text-right {Number(r ?? 0) < 0 ? 'text-destructive' : ''}">
										{formatRatio(r) || '–'}
									</td>
								{/each}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}

		{#if skipped > 0}
			<p class="text-sm text-muted-foreground">{t('reports.unconverted', { count: skipped })}</p>
		{/if}
		{#if unattributed > 0}
			<p class="text-sm text-muted-foreground">
				{t('reports.unattributed', { count: unattributed })}
			</p>
		{/if}
	</div>
{/if}
