<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import PositionsTable from '#lib/components/app/positions-table.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { formatRatio, isNegative } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type Portfolio = components['schemas']['Portfolio'];

	let portfolio = $state<Portfolio | null>(null);
	let error = $state('');
	const household = $derived(households.selected);
	const money = (m: Portfolio['value']) => formatMoney(minorOf(m), m.currency);

	$effect(() => {
		if (!households.loaded) return;
		const query = household ? { householdId: household.id } : {};
		let stale = false;
		portfolio = null;
		error = '';
		void request(api.GET('/portfolio', { params: { query } })).then((res) => {
			if (stale) return;
			if (res.ok) portfolio = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<svelte:head>
	<title>{pageTitle(t('portfolio.title'))}</title>
</svelte:head>

<h1 class="mb-2 text-3xl font-semibold tracking-tight">{t('portfolio.title')}</h1>
{#if portfolio}
	<p class="mb-6 text-sm text-muted-foreground">
		{household
			? t('portfolio.scope.household', { name: household.name, currency: portfolio.currency })
			: t('portfolio.scope.personal', { currency: portfolio.currency })}
	</p>
{/if}
<FormError message={error} />
{#if !households.loaded || (!portfolio && !error)}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{:else if portfolio}
	<div
		class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-2 xl:[&>:first-child]:col-span-full"
	>
		<Card.Root class="gap-4 rounded-2xl border-none p-5 shadow-sm">
			<dl class="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
				<div>
					<dt class="text-muted-foreground">{t('portfolio.value')}</dt>
					<dd class="text-xl font-semibold tabular-nums">{money(portfolio.value)}</dd>
				</div>
				<div>
					<dt class="text-muted-foreground">{t('portfolio.cost')}</dt>
					<dd class="text-xl tabular-nums">{money(portfolio.cost)}</dd>
				</div>
				<div>
					<dt class="text-muted-foreground">{t('portfolio.gain')}</dt>
					<dd
						class="text-xl tabular-nums {minorOf(portfolio.gain) < 0n
							? 'text-destructive'
							: 'text-emerald-600 dark:text-emerald-400'}"
					>
						{money(portfolio.gain)}
					</dd>
				</div>
				<div>
					<dt class="text-muted-foreground">{t('portfolio.return')}</dt>
					<dd
						class="text-xl tabular-nums {isNegative(portfolio.simpleReturn)
							? 'text-destructive'
							: ''}"
					>
						{formatRatio(portfolio.simpleReturn) || '–'}
					</dd>
				</div>
			</dl>
			{#if portfolio.incomplete > 0}
				<p class="text-sm text-muted-foreground">
					{t('invest.incomplete.count', { count: portfolio.incomplete })}
				</p>
			{/if}
			<p class="text-xs text-muted-foreground">{t('invest.simpleReturn')}</p>
		</Card.Root>

		{#if portfolio.accounts.length === 0}
			<p class="text-sm text-muted-foreground">{t('portfolio.empty')}</p>
		{/if}
		{#each portfolio.accounts as account (account.accountId)}
			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">
					<a
						class="hover:underline"
						href={resolve('/(app)/accounts/[accountId]', { accountId: account.accountId })}
					>
						{account.accountName}
					</a>
				</h2>
				<Card.Root class="rounded-2xl border-none p-5 shadow-sm">
					{#if account.positions.length === 0}
						<p class="text-sm text-muted-foreground">{t('invest.noPositions')}</p>
					{:else}
						<PositionsTable valuation={account} />
					{/if}
				</Card.Root>
			</section>
		{/each}
	</div>
{/if}
