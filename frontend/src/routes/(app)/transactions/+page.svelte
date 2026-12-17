<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import FormError from '#lib/components/app/form-error.svelte';
	import TransactionList from '#lib/components/app/transaction-list.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import {
		loadAccounts,
		loadCategoryGroups,
		type Account,
		type CategoryGroup
	} from '#lib/ledger/data.js';
	import { filtersFromParams, filtersToParams } from '#lib/ledger/filters.js';
	import { households } from '#lib/ledger/household.svelte.js';

	let accounts = $state<Account[]>([]);
	let categories = $state<CategoryGroup[]>([]);
	let error = $state('');

	void loadAccounts().then((res) => {
		if (res.ok) accounts = res.data;
		else error = res.message;
	});

	// the picked Household's lines, or every visible line in the personal view
	const householdId = $derived(households.selected?.id);

	// the trees the listed lines may use: the Household's, or the personal one and every Household's
	$effect(() => {
		if (!households.loaded) return;
		const selected = households.selected;
		const trees = selected
			? [{ householdId: selected.id, label: selected.name }]
			: [
					{ label: t('shell.personal') },
					...households.list.map((h) => ({ householdId: h.id, label: h.name })),
					// an archived Household's lines stay listed, so its tree must load too (#146)
					...households.archived.map((h) => ({ householdId: h.id, label: h.name }))
				];
		let stale = false;
		void loadCategoryGroups(trees).then((groups) => {
			if (!stale) categories = groups;
		});
		return () => {
			stale = true;
		};
	});

	// a category of the previous Household means nothing in the next one: drop it from the filters
	let previous: string | undefined | null = null;
	$effect(() => {
		// the first pick arrives with the Households, not from the User: wait for them (#143)
		if (!households.loaded) return;
		const id = householdId;
		if (previous !== null && previous !== id && page.url.searchParams.has('category')) {
			const kept = filtersFromParams(page.url.searchParams);
			const s = filtersToParams({ ...kept, categoryId: '' }, page.url.searchParams).toString();
			// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query
			void goto(`${resolve('/(app)/transactions')}${s ? `?${s}` : ''}`, {
				reset: false,
				replace: true
			});
		}
		previous = id;
	});
</script>

<svelte:head>
	<title>{pageTitle(t('nav.transactions'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<h1 class="text-3xl font-semibold tracking-tight">{t('nav.transactions')}</h1>
	<div class="flex gap-2">
		<Button variant="outline" href={resolve('/(app)/transactions/transfer')}>
			{t('transfer.title')}
		</Button>
		<Button href={resolve('/(app)/transactions/new')}>{t('tx.new')}</Button>
	</div>
</header>

<FormError message={error} />

{#if households.loaded}
	<TransactionList {householdId} {accounts} {categories} />
{/if}
