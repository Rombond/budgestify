<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { api } from '#lib/api/client.js';
	import AccountBadge from '#lib/components/app/account-badge.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import {
		loadMembers,
		SELECT_CLASS,
		type Account,
		type CategoryGroup,
		type Transaction
	} from '#lib/ledger/data.js';
	import { optionLabel, optionPath } from '#lib/ledger/categories.js';
	import {
		EMPTY_FILTERS,
		filtersFromParams,
		filtersToParams,
		isFiltered,
		transactionQuery,
		validRange,
		type TransactionFilters
	} from '#lib/ledger/filters.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	let {
		accountId,
		householdId,
		accounts,
		categories
	}: {
		accountId?: string;
		householdId?: string;
		accounts: Account[];
		/** Every category tree the listed lines may use (personal, Households). */
		categories: CategoryGroup[];
	} = $props();

	// the applied filters live in the URL; the form edits a draft, reset whenever the URL changes, until "Filter"
	const filters = $derived(filtersFromParams(page.url.searchParams));
	// (a writable $derived: edited by the form, recomputed from the URL whenever it changes)
	let draft = $derived<TransactionFilters>({ ...filters });

	let rows = $state<Transaction[]>([]);
	let cursor = $state<string | undefined>();
	let loading = $state(false);
	let error = $state('');
	let memberNames = $state<Record<string, string>>({});

	const accountById = $derived(new Map(accounts.map((a) => [a.id, a])));
	const categoryName = $derived(
		new Map(categories.flatMap((g) => g.options.map((c) => [c.id, optionPath(c)] as const)))
	);

	// Member names of the Households in view, for the Personal charge badge
	$effect(() => {
		const ids = categories.flatMap((g) => (g.householdId ? [g.householdId] : []));
		let stale = false;
		void Promise.all(ids.map(loadMembers)).then((results) => {
			if (stale) return;
			const out: Record<string, string> = {};
			for (const res of results) {
				if (res.ok) for (const m of res.data) out[m.userId] = m.displayName;
			}
			memberNames = out;
		});
		return () => {
			stale = true;
		};
	});

	// only the latest request may write the list (filters can change while a page is loading)
	let seq = 0;

	async function fetchPage(reset: boolean, scope: { accountId?: string; householdId?: string }) {
		const mine = ++seq;
		loading = true;
		error = '';
		const res = await request(
			api.GET('/transactions', {
				params: { query: transactionQuery(scope, filters, reset ? undefined : cursor) }
			})
		);
		if (mine !== seq) return;
		loading = false;
		if (!res.ok) {
			error = res.message;
			if (reset) rows = [];
			return;
		}
		if (reset) rows = res.data.transactions;
		else {
			// a line recorded meanwhile can shift the pages: never show one twice
			const seen = new Set(rows.map((r) => r.id));
			rows = [...rows, ...res.data.transactions.filter((r) => !seen.has(r.id))];
		}
		cursor = res.data.nextCursor;
	}

	// a new scope or new filters start over from the first page
	$effect(() => {
		void fetchPage(true, { accountId, householdId });
	});

	function navigate(next: TransactionFilters) {
		const q = filtersToParams(next, page.url.searchParams).toString();
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- same page, only the query changes
		void goto(`${page.url.pathname}${q ? `?${q}` : ''}`, { reset: false, replace: true });
	}

	function apply(e: SubmitEvent) {
		e.preventDefault();
		if (!validRange(draft)) {
			error = t('tx.filter.badRange');
			return;
		}
		navigate(draft);
	}
</script>

<div class="flex flex-col gap-4">
	<Card.Root class="rounded-2xl border-none shadow-sm">
		<Card.Content>
			<form class="grid gap-3 sm:grid-cols-[1fr_1fr_1.5fr_auto] sm:items-end" onsubmit={apply}>
				<div class="grid grid-cols-2 gap-3 sm:contents">
					<div class="grid gap-1.5">
						<Label for="f-from">{t('tx.filter.from')}</Label>
						<Input id="f-from" type="date" bind:value={draft.from} />
					</div>
					<div class="grid gap-1.5">
						<Label for="f-to">{t('tx.filter.to')}</Label>
						<Input id="f-to" type="date" bind:value={draft.to} />
					</div>
				</div>
				<div class="grid gap-1.5">
					<Label for="f-category">{t('tx.field.category')}</Label>
					<select id="f-category" class={SELECT_CLASS} bind:value={draft.categoryId}>
						<option value="">{t('tx.filter.allCategories')}</option>
						{#each categories as g (g.householdId ?? '')}
							<optgroup label={g.label}>
								{#each g.options as c (c.id)}
									<option value={c.id}>{'  '.repeat(c.depth)}{optionLabel(c)}</option>
								{/each}
							</optgroup>
						{/each}
					</select>
				</div>
				<div class="flex gap-2">
					<Button type="submit">{t('tx.filter.apply')}</Button>
					{#if isFiltered(filters)}
						<Button type="button" variant="ghost" onclick={() => navigate(EMPTY_FILTERS)}>
							{t('tx.filter.clear')}
						</Button>
					{/if}
				</div>
			</form>
		</Card.Content>
	</Card.Root>

	<FormError message={error} />

	<div aria-live="polite" class="contents">
		{#if rows.length === 0 && !loading}
			<p class="text-sm text-muted-foreground">
				{isFiltered(filters) ? t('tx.emptyFiltered') : t('tx.empty')}
			</p>
		{/if}
	</div>
	{#if rows.length > 0}
		<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
			{#each rows as tx (tx.id)}
				{@const amount = minorOf(tx.amount)}
				<a
					href={resolve('/(app)/transactions/[transactionId]', { transactionId: tx.id })}
					class="flex items-center gap-3 px-5 py-3 transition-colors hover:bg-muted/60"
				>
					<div class="flex min-w-0 flex-1 flex-col gap-0.5">
						<span class="truncate font-medium">
							{tx.description || t('tx.noDescription')}
						</span>
						<span class="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
							<span class="shrink-0">{formatDate(tx.date + 'T00:00:00')}</span>
							{#if !accountId && accountById.has(tx.accountId)}
								<span>·</span>
								<AccountBadge account={accountById.get(tx.accountId)!} />
							{/if}
							{#if tx.categoryId && categoryName.has(tx.categoryId)}
								<span class="truncate">· {categoryName.get(tx.categoryId)}</span>
							{/if}
						</span>
						<span class="flex flex-wrap gap-1">
							{#if tx.transferId}<Badge variant="outline">{t('tx.transfer')}</Badge>{/if}
							{#if tx.shared}<Badge variant="secondary">{t('tx.shared')}</Badge>{/if}
							{#if tx.personalChargeUserId}
								<Badge variant="outline">
									{memberNames[tx.personalChargeUserId]
										? t('tx.personalChargeOf', { name: memberNames[tx.personalChargeUserId] })
										: t('tx.personalCharge')}
								</Badge>
							{/if}
						</span>
					</div>
					<span
						class={[
							'font-medium tabular-nums',
							amount > 0n && 'text-emerald-600 dark:text-emerald-400'
						]}
					>
						{formatMoney(amount, tx.amount.currency)}
					</span>
				</a>
			{/each}
		</Card.Root>
	{/if}

	<div aria-live="polite" class="contents">
		{#if loading}
			<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
		{/if}
	</div>
	{#if !loading && cursor}
		<Button variant="outline" onclick={() => fetchPage(false, { accountId, householdId })}>
			{t('tx.loadMore')}
		</Button>
	{/if}
</div>
