<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { monthRange } from '#lib/budget/cashflow.js';
	import { loadCashflow, type CashflowData } from '#lib/budget/cashflow-load.js';
	import { monthFromParams } from '#lib/budget/month.js';
	import CashflowChart from '#lib/components/app/cashflow-chart.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import MonthPicker from '#lib/components/app/month-picker.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';

	// the month lives in the URL (?month=YYYY-MM), so it survives a reload and can be linked
	const month = $derived(monthFromParams(page.url.searchParams));
	const monthLabel = $derived(
		formatDate(`${month}-01T00:00:00`, { month: 'long', year: 'numeric' })
	);
	const householdId = $derived(households.selected?.id);

	let data = $state<CashflowData | null>(null);
	let error = $state('');

	function pickMonth(m: string) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query
		void goto(`${resolve('/(app)/cashflow')}?month=${m}`, { replace: true });
	}

	$effect(() => {
		if (!households.loaded) return;
		void households.list;
		let stale = false;
		data = null;
		error = '';
		void loadCashflow(month, householdId, true).then((res) => {
			if (stale) return;
			if (res.ok) data = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});

	const currency = $derived(data?.flow.currency ?? '');
	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	const net = $derived(
		data?.flow.income && data.flow.expenses
			? ({
					minor: (minorOf(data.flow.income) - minorOf(data.flow.expenses)).toString(),
					currency: data.flow.income.currency
				} satisfies Money)
			: null
	);

	const transactionsQuery = $derived.by(() => {
		const { from, to } = monthRange(month);
		return `from=${from}&to=${to}`;
	});
</script>

<svelte:head>
	<title>{pageTitle(t('nav.cashflow'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-end justify-between gap-3">
	<div>
		<h1 class="text-3xl font-semibold tracking-tight">{t('nav.cashflow')}</h1>
		<p class="text-muted-foreground">
			{households.selected
				? t('home.scope.household', { name: households.selected.name, month: monthLabel })
				: t('home.scope.personal', { month: monthLabel })}
		</p>
	</div>
	<div class="flex flex-wrap items-center gap-2">
		<MonthPicker {month} onchange={pickMonth} />
		<Button variant="outline" href={`${resolve('/(app)/transactions')}?${transactionsQuery}`}>
			{t('cashflow.seeTransactions')}
		</Button>
	</div>
</header>

<FormError message={error} />

{#if data === null}
	{#if !error}<p class="text-sm text-muted-foreground" aria-live="polite">
			{t('common.loading')}
		</p>{/if}
{:else}
	<div class="flex flex-col gap-6">
		{#if data.flow.income && data.flow.expenses && net}
			<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
				<Card.Root class="gap-1 rounded-2xl border-none py-4 shadow-sm">
					<Card.Content>
						<dl>
							<dt class="text-sm text-muted-foreground">{t('cashflow.income')}</dt>
							<dd class="text-2xl font-semibold tabular-nums">{money(data.flow.income)}</dd>
						</dl>
					</Card.Content>
				</Card.Root>
				<Card.Root class="gap-1 rounded-2xl border-none py-4 shadow-sm">
					<Card.Content>
						<dl>
							<dt class="text-sm text-muted-foreground">{t('cashflow.expenses')}</dt>
							<dd class="text-2xl font-semibold tabular-nums">{money(data.flow.expenses)}</dd>
						</dl>
					</Card.Content>
				</Card.Root>
				<Card.Root class="gap-1 rounded-2xl border-none py-4 shadow-sm">
					<Card.Content>
						<dl>
							<dt class="text-sm text-muted-foreground">
								{minorOf(net) < 0n ? t('cashflow.deficit') : t('cashflow.leftOver')}
							</dt>
							<dd
								class="text-2xl font-semibold tabular-nums {minorOf(net) < 0n
									? 'text-destructive'
									: ''}"
							>
								{money(net)}
							</dd>
						</dl>
					</Card.Content>
				</Card.Root>
			</div>
			<p class="-mt-3 text-xs text-muted-foreground">
				{t('cashflow.currencyNote', { currency })}
				{#if data.flow.personalCharges}
					{t('cashflow.personalCharges', { amount: money(data.flow.personalCharges) })}
				{/if}
			</p>
		{/if}

		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Content class="flex flex-col gap-3">
				<CashflowChart flow={data.flow} names={data.names} {month} {householdId} />
			</Card.Content>
		</Card.Root>
	</div>
{/if}
