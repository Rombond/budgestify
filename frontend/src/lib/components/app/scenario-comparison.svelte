<script lang="ts">
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDelta } from '#lib/budget/scenario.js';
	import {
		DEFAULT_MEDIAN_MONTHS,
		byCurrency,
		comparisonBody,
		isFutureMonth,
		manualEntries,
		manualKey,
		medianMonths,
		seedManual,
		tone,
		type BaselineEntry,
		type BaselineMode,
		type Comparison,
		type ComparisonRow
	} from '#lib/budget/whatif.js';
	import { optionPath, type CategoryOption } from '#lib/ledger/categories.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import type { ScenarioLineKind } from '#lib/budget/scenario.js';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	/**
	 * A Scenario's what-if comparison for a month, by category and income. A past or the current month is compared
	 * with its actuals; a future one with medians of the last complete months or numbers entered by hand.
	 * categories: the categories of the Scenario's tree, for names and for the manual numbers. currency: the one the
	 * manual numbers are in until the server names the Scenario's own (oncurrency gets it). version: bump to compare again after a save.
	 */
	let {
		scenarioId,
		month,
		categories,
		currency,
		oncurrency,
		version = 0
	}: {
		scenarioId: string;
		month: string;
		categories: CategoryOption[];
		currency?: string;
		oncurrency?: (currency: string) => void;
		version?: number;
	} = $props();

	let mode = $state<BaselineMode>('medians');
	let monthsText = $state(String(DEFAULT_MEDIAN_MONTHS));
	let manual = $state<Record<string, string>>({});
	// the numbers entered by hand are compared only when asked, for the month they were applied to
	let applied = $state<{ month: string; entries: BaselineEntry[] } | null>(null);
	let manualError = $state('');
	let result = $state<Comparison | null>(null);
	let error = $state('');
	let loading = $state(false);

	const future = $derived(isFutureMonth(month));
	const months = $derived(medianMonths(monthsText));
	const names = $derived(new Map(categories.map((o) => [o.id, optionPath(o)])));
	const groups = $derived(result ? byCurrency(result) : []);

	const nameOf = (id: string | undefined) =>
		id ? (names.get(id) ?? t('budget.whatif.unknownCategory')) : t('budget.whatif.uncategorised');

	// the request to send, or null while the numbers cannot make one (an invalid number of months)
	const body = $derived(
		future && mode === 'medians' && months === null
			? null
			: future && mode === 'manual' && applied?.month !== month
				? null
				: comparisonBody(month, {
						mode,
						months: months ?? DEFAULT_MEDIAN_MONTHS,
						entries: applied?.entries ?? []
					})
	);
	const numbersCurrency = $derived(result?.currency ?? currency ?? '');

	$effect(() => {
		const b = body;
		const id = scenarioId;
		void version;
		if (!b) return;
		let gone = false;
		loading = true;
		error = '';
		void request(
			api.POST('/budget/scenarios/{scenarioId}/compare', {
				params: { path: { scenarioId: id } },
				body: b
			})
		).then((res) => {
			if (gone) return;
			loading = false;
			if (res.ok) {
				result = res.data;
				if (res.data.currency) oncurrency?.(res.data.currency);
			} else error = res.message;
		});
		return () => {
			gone = true;
		};
	});

	function chooseMode(next: BaselineMode) {
		// start the numbers from the medians on screen, so only what changes needs typing
		if (next === 'manual' && Object.keys(manual).length === 0 && result?.basis === 'medians')
			manual = seedManual(result.rows, numbersCurrency, decimalSeparator());
		if (next === 'manual') result = null; // nothing to compare until the numbers are applied
		mode = next;
	}

	function applyManual(e: SubmitEvent) {
		e.preventDefault();
		manualError = '';
		const res = manualEntries(manual, numbersCurrency, decimalSeparator());
		if (!res.ok) {
			const sep = res.error.key.indexOf(':');
			manualError = t('budget.whatif.manualError', {
				name: nameOf(res.error.key.slice(sep + 1) || undefined)
			});
			return;
		}
		applied = { month, entries: res.entries };
	}

	const incomeCategories = $derived(categories.filter((o) => o.kind === 'income'));
	const spendingCategories = $derived(categories.filter((o) => o.kind !== 'income'));

	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	const delta = (m: Money) => formatDelta(minorOf(m), (abs) => formatMoney(abs, m.currency));
	const toneClass = (kind: ScenarioLineKind | 'leftOver', m: Money) =>
		({
			good: 'text-emerald-600 dark:text-emerald-400',
			bad: 'text-destructive',
			none: 'text-muted-foreground'
		})[tone(kind, minorOf(m))];

	const basisKey = $derived(
		result
			? (
					{
						actuals: 'budget.whatif.basis.actuals',
						medians: 'budget.whatif.basis.medians',
						manual: 'budget.whatif.basis.manual'
					} as const
				)[result.basis]
			: 'budget.whatif.basis.actuals'
	);
</script>

{#snippet rowList(rows: ComparisonRow[], kind: ScenarioLineKind, heading: string)}
	{#if rows.length > 0}
		<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
			<h4 class="bg-muted/50 px-5 py-2 text-sm font-medium">{heading}</h4>
			{#each rows as r (r.categoryId ?? '')}
				<div class="flex flex-col gap-1 px-5 py-3">
					<span class="text-sm font-medium">{nameOf(r.categoryId)}</span>
					<dl class="grid grid-cols-3 gap-2 text-sm tabular-nums">
						<div>
							<dt class="text-xs text-muted-foreground">{t('budget.whatif.baseline')}</dt>
							<dd>{money(r.baseline)}</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">{t('budget.whatif.scenario')}</dt>
							<dd>{money(r.scenario)}</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">{t('budget.whatif.difference')}</dt>
							<dd class={toneClass(kind, r.delta)}>{delta(r.delta)}</dd>
						</div>
					</dl>
				</div>
			{/each}
		</Card.Root>
	{/if}
{/snippet}

<div class="flex flex-col gap-4">
	{#if future}
		<fieldset class="flex flex-col gap-3">
			<legend class="mb-1 text-sm font-medium">{t('budget.whatif.baselineMode')}</legend>
			<div class="flex flex-wrap gap-4 text-sm">
				<label class="flex items-center gap-2">
					<input
						type="radio"
						name="baseline-mode"
						value="medians"
						checked={mode === 'medians'}
						onchange={() => chooseMode('medians')}
					/>
					{t('budget.whatif.mode.medians')}
				</label>
				<label class="flex items-center gap-2">
					<input
						type="radio"
						name="baseline-mode"
						value="manual"
						checked={mode === 'manual'}
						onchange={() => chooseMode('manual')}
					/>
					{t('budget.whatif.mode.manual')}
				</label>
			</div>
			{#if mode === 'medians'}
				<div class="grid max-w-xs gap-1">
					<Label for="wi-months">{t('budget.whatif.months')}</Label>
					<Input id="wi-months" inputmode="numeric" bind:value={monthsText} />
					{#if months === null}
						<p class="text-sm text-destructive">{t('budget.whatif.monthsError')}</p>
					{/if}
				</div>
			{:else}
				<form class="flex flex-col gap-4" onsubmit={applyManual}>
					<p class="text-sm text-muted-foreground">
						{t('budget.whatif.manualHint', { currency: numbersCurrency })}
					</p>
					<FormError message={manualError} />
					{#each [{ kind: 'income' as const, heading: t('budget.whatif.income'), list: incomeCategories }, { kind: 'charge' as const, heading: t('budget.whatif.spending'), list: spendingCategories }] as group (group.kind)}
						<div class="grid gap-3 sm:grid-cols-2">
							<h4 class="text-sm font-medium sm:col-span-2">{group.heading}</h4>
							{#each [undefined, ...group.list] as o (o?.id ?? '')}
								{@const key = manualKey(group.kind, o?.id ?? '')}
								<div class="grid gap-1">
									<Label for="wi-{key}">
										{o ? optionPath(o) : t('budget.whatif.uncategorised')}
									</Label>
									<Input
										id="wi-{key}"
										inputmode="decimal"
										autocomplete="off"
										placeholder="0"
										value={manual[key] ?? ''}
										oninput={(e) => (manual[key] = e.currentTarget.value)}
									/>
								</div>
							{/each}
						</div>
					{/each}
					<Button type="submit" class="self-start" disabled={loading}>
						{t('budget.whatif.compare')}
					</Button>
				</form>
			{/if}
		</fieldset>
	{/if}

	<FormError message={error} />
	{#if result}
		<p class="text-sm text-muted-foreground">
			{t(basisKey, { count: result.monthsUsed })}
		</p>
		{#if result.ignoredChargeIds.length + result.ignoredCategoryIds.length > 0}
			<Alert.Root>
				<TriangleAlertIcon />
				<Alert.Description>
					{t('budget.whatif.ignored', {
						count: result.ignoredChargeIds.length + result.ignoredCategoryIds.length
					})}
				</Alert.Description>
			</Alert.Root>
		{/if}
		{#if groups.length === 0}
			<p class="text-sm text-muted-foreground">{t('budget.whatif.empty')}</p>
		{/if}
		{#each groups as g (g.currency)}
			<section class="flex flex-col gap-3" aria-label={g.currency}>
				{#if groups.length > 1}
					<h3 class="font-medium">{g.currency}</h3>
				{/if}
				{#if g.totals}
					<Card.Root class="rounded-2xl border-none shadow-sm">
						<Card.Content class="flex flex-col gap-2">
							<table class="w-full text-sm">
								<caption class="sr-only">{t('budget.whatif.total')}</caption>
								<thead>
									<tr class="text-xs text-muted-foreground">
										<td></td>
										<th scope="col" class="px-1 text-right font-normal">
											{t('budget.whatif.baseline')}
										</th>
										<th scope="col" class="px-1 text-right font-normal">
											{t('budget.whatif.scenario')}
										</th>
										<th scope="col" class="pl-1 text-right font-normal">
											{t('budget.whatif.difference')}
										</th>
									</tr>
								</thead>
								<tbody class="tabular-nums">
									{#each [{ k: 'income' as const, label: t('budget.whatif.income'), kind: 'income' as const }, { k: 'spending' as const, label: t('budget.whatif.spending'), kind: 'charge' as const }, { k: 'leftOver' as const, label: t('budget.whatif.leftOver'), kind: 'leftOver' as const }] as line (line.k)}
										<tr class={line.k === 'leftOver' ? 'border-t font-semibold' : ''}>
											<th scope="row" class="py-1 pr-1 text-left font-[inherit]">{line.label}</th>
											<td class="px-1 text-right">{money(g.totals.baseline[line.k])}</td>
											<td class="px-1 text-right">{money(g.totals.scenario[line.k])}</td>
											<td class="pl-1 text-right {toneClass(line.kind, g.totals.delta[line.k])}">
												{delta(g.totals.delta[line.k])}
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</Card.Content>
					</Card.Root>
				{/if}
				{@render rowList(g.income, 'income', t('budget.whatif.income'))}
				{@render rowList(g.spending, 'charge', t('budget.whatif.spending'))}
			</section>
		{/each}
	{:else if !error && body}
		<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
	{/if}
</div>
