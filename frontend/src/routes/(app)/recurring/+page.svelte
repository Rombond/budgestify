<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import ChargeSuggestions from '#lib/components/app/charge-suggestions.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { ruleText } from '#lib/components/app/rule-text.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { today } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { nextAmount, type RecurringCharge } from '#lib/ledger/recurring.js';
	import { request } from '#lib/ledger/request.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	let charges = $state<RecurringCharge[] | null>(null);
	let error = $state('');
	let includeArchived = $state(false);
	// bumped after a suggestion is accepted, to reload the list
	let version = $state(0);

	// the picked Household's charges, or every visible charge in the personal view
	$effect(() => {
		if (!households.loaded) return;
		const householdId = households.selected?.id;
		const archived = includeArchived;
		void version;
		let stale = false;
		charges = null;
		error = '';
		void request(
			api.GET('/recurring-charges', {
				params: { query: { includeArchived: archived, ...(householdId ? { householdId } : {}) } }
			})
		).then((res) => {
			if (stale) return;
			if (res.ok) charges = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<svelte:head>
	<title>{pageTitle(t('recurring.title'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<h1 class="text-3xl font-semibold tracking-tight">{t('recurring.title')}</h1>
	<div class="flex gap-2">
		<Button variant="outline" href={resolve('/(app)/recurring/upcoming')}>
			{t('recurring.upcoming')}
		</Button>
		<Button href={resolve('/(app)/recurring/new')}>{t('recurring.new')}</Button>
	</div>
</header>

<ChargeSuggestions onaccepted={() => version++} />

<label class="mb-4 flex items-center gap-2 text-sm">
	<input type="checkbox" bind:checked={includeArchived} />
	{t('recurring.showArchived')}
</label>

<FormError message={error} />

{#if charges}
	{#if charges.length === 0}
		<p class="text-sm text-muted-foreground">{t('recurring.empty')}</p>
	{:else}
		<Card.Root
			class="gap-0 divide-y overflow-hidden py-0 xl:block xl:columns-2 xl:gap-0 xl:[&>*]:break-inside-avoid"
		>
			{#each charges as c (c.id)}
				{@const next = nextAmount(c, today())}
				<a
					href={resolve('/(app)/recurring/[chargeId]', { chargeId: c.id })}
					class="flex items-center gap-3 px-5 py-4 transition-colors hover:bg-muted/60"
				>
					<CategoryIcon categoryId={c.categoryId} />
					<div class="min-w-0 flex-1">
						<div class="flex flex-wrap items-center gap-2 font-medium">
							<span class="truncate">{c.name}</span>
							{#if c.shared}<Badge variant="secondary">{t('tx.shared')}</Badge>{/if}
							{#if c.archived}<Badge variant="outline">{t('recurring.archived')}</Badge>{/if}
						</div>
						<p class="text-sm text-muted-foreground">{ruleText(c.schedule)}</p>
						{#if c.monthlySetAside}
							{@const aside = minorOf(c.monthlySetAside)}
							<p class="text-sm text-muted-foreground">
								{t('recurring.setAside.monthly', {
									amount: formatMoney(aside < 0n ? -aside : aside, c.monthlySetAside.currency)
								})}
							</p>
						{/if}
						{#if next?.from}
							<p class="text-sm text-muted-foreground">
								{t('recurring.amounts.next', {
									amount: formatMoney(minorOf(next.amount), next.amount.currency),
									date: formatDate(`${next.from}T00:00:00`)
								})}
							</p>
						{/if}
						{#if c.priceChange}
							<p class="text-sm text-destructive">
								{t('recurring.price.now', {
									amount: formatMoney(minorOf(c.priceChange.amount), c.priceChange.amount.currency)
								})}
							</p>
						{/if}
					</div>
					<span class="font-medium tabular-nums">
						{formatMoney(minorOf(c.currentAmount), c.currentAmount.currency)}
					</span>
					<ChevronRightIcon class="size-4 text-muted-foreground" />
				</a>
			{/each}
		</Card.Root>
	{/if}
{:else if !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
