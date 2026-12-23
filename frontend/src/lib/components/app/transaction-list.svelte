<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { api } from '#lib/api/client.js';
	import AccountBadge from '#lib/components/app/account-badge.svelte';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import HueIcon from '#lib/components/app/hue-icon.svelte';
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
	import { optionTreeLabel, optionPath } from '#lib/ledger/categories.js';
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
	import { households } from '#lib/ledger/household.svelte.js';
	import { loadPending, type PendingLine } from '#lib/ledger/pending.js';
	import { request } from '#lib/ledger/request.js';
	import { MAX_RUN_LINES } from '#lib/ledger/review.js';
	import { announceRun, createRun } from '#lib/ledger/runs.js';

	import ArrowLeftRightIcon from '@lucide/svelte/icons/arrow-left-right';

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

	// the tags the filter form offers: those already in use, the most used first (issue #152)
	let knownTags = $state<string[]>([]);
	$effect(() => {
		const scope = householdId ? { householdId } : {};
		let stale = false;
		knownTags = [];
		void request(api.GET('/tags', { params: { query: scope } })).then((res) => {
			if (!stale && res.ok) knownTags = res.data;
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

	// filters a link set (from the Cashflow) that the form does not show: said, and removable one by one
	const narrowed = $derived(
		[
			filters.owner && {
				key: 'owner',
				label: t(filters.owner === 'me' ? 'tx.chip.mine' : 'tx.chip.shared'),
				without: { owner: '' as const }
			},
			filters.sign && {
				key: 'sign',
				label: t(filters.sign === 'in' ? 'tx.chip.in' : 'tx.chip.out'),
				without: { sign: '' as const }
			},
			filters.tag && {
				key: 'tag',
				label: t('tx.chip.tag', { tag: filters.tag }),
				without: { tag: '' }
			},
			filters.noTransfers && {
				key: 'transfers',
				label: t('tx.chip.noTransfers'),
				without: { noTransfers: false }
			}
		].filter((c) => !!c)
	);

	let pending = $state<PendingLine[]>([]);
	$effect(() => {
		const scope = accountId ? { accountId } : householdId ? { householdId } : {};
		let stale = false;
		pending = [];
		void loadPending(scope).then((list) => {
			if (!stale) pending = list;
		});
		return () => {
			stale = true;
		};
	});

	// multi-select: set one category on the ticked lines (a `lines` run, undoable)
	let selecting = $state(false);
	const selected = new SvelteSet<string>();
	let setCategory = $state('');
	let replaceUser = $state(false);
	// where the ticked lines go when shared: a Household, or private again
	let shareWith = $state('');
	let applying = $state(false);

	// how many chosen lines already have a category the User set themselves
	const ownChoices = $derived(
		rows.filter((r) => selected.has(r.id) && r.categoryId && r.categorySource === 'user').length
	);

	// nothing of their own left among the ticked lines: the replace flag goes
	$effect(() => {
		if (ownChoices === 0) replaceUser = false;
	});

	// another filter or scope shows other lines: the ticks no longer mean what they did
	$effect(() => {
		void filters;
		void accountId;
		void householdId;
		untrack(() => selected.clear());
	});

	function stopSelecting() {
		selecting = false;
		selected.clear();
		setCategory = '';
		replaceUser = false;
		shareWith = '';
	}

	async function applyCategory() {
		if (!setCategory || selected.size === 0) return;
		applying = true;
		error = '';
		const res = await createRun({
			mode: 'lines',
			categoryId: setCategory,
			transactionIds: [...selected],
			// a multi-select is the User's own act: it replaces automatic categories, theirs only when they tick
			replaceAutomatic: true,
			replaceUser
		});
		applying = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		announceRun(res.data, () => void fetchPage(true, { accountId, householdId }));
		stopSelecting();
		void fetchPage(true, { accountId, householdId });
	}

	/** Shares the ticked lines with a Household, or makes them private again (an undoable run). */
	async function share(shareWithHouseholdId?: string) {
		applying = true;
		error = '';
		const res = await createRun({
			mode: 'share',
			transactionIds: [...selected],
			...(setCategory ? { categoryId: setCategory } : {}),
			...(shareWithHouseholdId ? { shareWithHouseholdId } : {})
		});
		applying = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		// the toast says what was shared: with which Household, or private again
		const householdName = shareWithHouseholdId
			? households.list.find((h) => h.id === shareWithHouseholdId)?.name
			: undefined;
		announceRun(
			res.data,
			() => void fetchPage(true, { accountId, householdId }),
			'share',
			householdName
		);
		stopSelecting();
		void fetchPage(true, { accountId, householdId });
	}

	function navigate(next: TransactionFilters) {
		const q = filtersToParams(next, page.url.searchParams).toString();
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- same page, only the query changes
		void goto(`${page.url.pathname}${q ? `?${q}` : ''}`, { reset: false, replace: true });
	}

	// on a phone only the search shows: the transactions come first
	let moreFilters = $state(false);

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
	<Card.Root>
		<Card.Content>
			<form class="grid gap-3 xl:grid-cols-[1fr_1fr_1.5fr_auto_auto] xl:items-end" onsubmit={apply}>
				<div class="grid w-full gap-1.5">
					<Label for="f-q">{t('tx.filter.search')}</Label>
					<Input
						id="f-q"
						type="search"
						maxlength={200}
						placeholder={t('tx.filter.searchHint')}
						bind:value={draft.q}
					/>
				</div>
				<Button
					type="button"
					variant="ghost"
					class="justify-self-start xl:hidden"
					aria-expanded={moreFilters}
					aria-controls="f-more"
					onclick={() => (moreFilters = !moreFilters)}
				>
					{moreFilters ? t('tx.filter.less') : t('tx.filter.more')}
				</Button>
				<div
					id="f-more"
					class={[moreFilters ? 'grid gap-3 sm:grid-cols-2' : 'hidden', 'xl:contents']}
				>
					{#if !accountId && accounts.length > 1}
						<div class="grid gap-1.5">
							<Label for="f-account">{t('tx.field.account')}</Label>
							<select id="f-account" class={SELECT_CLASS} bind:value={draft.accountId}>
								<option value="">{t('tx.filter.allAccounts')}</option>
								{#each accounts as a (a.id)}<option value={a.id}>{a.name}</option>{/each}
							</select>
						</div>
					{/if}
					<div class="grid grid-cols-2 gap-3 xl:contents">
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
										<option value={c.id}>{optionTreeLabel(c)}</option>
									{/each}
								</optgroup>
							{/each}
						</select>
					</div>
					{#if knownTags.length > 0}
						<div class="grid gap-1.5">
							<Label for="f-tag">{t('tx.filter.tag')}</Label>
							<select id="f-tag" class={SELECT_CLASS} bind:value={draft.tag}>
								<option value="">{t('tx.filter.allTags')}</option>
								{#each knownTags as tag (tag)}
									<option value={tag}>#{tag}</option>
								{/each}
								{#if filters.tag && !knownTags.includes(filters.tag)}
									<option value={filters.tag}>#{filters.tag}</option>
								{/if}
							</select>
						</div>
					{/if}
					<label class="flex items-center gap-2 pb-2 text-sm font-medium">
						<input type="checkbox" bind:checked={draft.uncategorised} />
						{t('tx.filter.uncategorised')}
					</label>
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

	{#if narrowed.length > 0}
		<ul class="flex flex-wrap gap-2" aria-label={t('tx.chip.label')}>
			{#each narrowed as c (c.key)}
				<li>
					<Button
						size="sm"
						variant="secondary"
						aria-label={t('tx.chip.remove', { filter: c.label })}
						onclick={() => navigate({ ...filters, ...c.without })}
					>
						{c.label} <span aria-hidden="true">×</span>
					</Button>
				</li>
			{/each}
		</ul>
	{/if}

	{#if pending.length > 0 && !isFiltered(filters)}
		<Card.Root
			class="gap-0 divide-y overflow-hidden py-0 text-muted-foreground"
			role="region"
			aria-label={t('tx.pending.title')}
		>
			<p class="px-5 py-2 text-xs">{t('tx.pending.hint')}</p>
			{#each pending as p (p.id)}
				<div class="flex items-center gap-3 px-5 py-2 text-sm">
					<CategoryIcon categoryId={p.categoryId} size="sm" />
					<span class="min-w-0 flex-1 truncate">
						{formatDate(p.date + 'T00:00:00')} · {p.description || t('tx.noDescription')}
						{#if p.categoryId && categoryName.has(p.categoryId)}· {categoryName.get(
								p.categoryId
							)}{/if}
					</span>
					<Badge variant="outline">{t('tx.pending.badge')}</Badge>
					<span class="tabular-nums">{formatMoney(minorOf(p.amount), p.amount.currency)}</span>
				</div>
			{/each}
		</Card.Root>
	{/if}

	<FormError message={error} />

	<div aria-live="polite" class="contents">
		{#if rows.length === 0 && !loading}
			<p class="text-sm text-muted-foreground">
				{isFiltered(filters) ? t('tx.emptyFiltered') : t('tx.empty')}
			</p>
		{/if}
	</div>
	{#if rows.length > 0}
		<div class="flex flex-wrap items-center gap-2">
			{#if selecting}
				<span class="text-sm font-medium" aria-live="polite">
					{t('tx.select.count', { count: selected.size })}
				</span>
				<label class="sr-only" for="select-category">{t('tx.select.category')}</label>
				<select id="select-category" class={[SELECT_CLASS, 'sm:max-w-64']} bind:value={setCategory}>
					<option value="">{t('review.pick')}</option>
					{#each categories as g (g.householdId ?? '')}
						<optgroup label={g.label}>
							{#each g.options as c (c.id)}
								<option value={c.id}>{optionTreeLabel(c)}</option>
							{/each}
						</optgroup>
					{/each}
				</select>
				{#if ownChoices > 0}
					<label class="flex items-center gap-2 text-sm">
						<input type="checkbox" bind:checked={replaceUser} />
						{t('tx.select.replaceUser', { count: ownChoices })}
					</label>
				{/if}
				<Button disabled={applying || !setCategory || selected.size === 0} onclick={applyCategory}>
					{t('tx.select.apply')}
				</Button>
				{#if households.list.length > 0}
					<label class="sr-only" for="select-share">{t('tx.select.share')}</label>
					<select
						id="select-share"
						class={[SELECT_CLASS, 'sm:max-w-56']}
						bind:value={shareWith}
						disabled={applying || selected.size === 0}
					>
						<option value="">{t('tx.select.share')}</option>
						{#each households.list as h (h.id)}
							<option value={h.id}>{t('tx.select.shareWith', { household: h.name })}</option>
						{/each}
						<option value="private">{t('tx.select.private')}</option>
					</select>
					<Button
						disabled={applying || !shareWith || selected.size === 0}
						onclick={() => share(shareWith === 'private' ? undefined : shareWith)}
					>
						{t('tx.select.shareGo')}
					</Button>
				{/if}
				<Button variant="ghost" onclick={stopSelecting}>{t('common.cancel')}</Button>
				<p class="w-full text-xs text-muted-foreground">{t('tx.select.hint')}</p>
			{:else}
				<Button variant="outline" onclick={() => (selecting = true)}>{t('tx.select.start')}</Button>
			{/if}
		</div>
		<Card.Root class="gap-0 divide-y overflow-hidden py-0">
			{#each rows as tx (tx.id)}
				{@const amount = minorOf(tx.amount)}
				<div class="flex flex-wrap items-center transition-colors hover:bg-muted/60">
					{#if selecting}
						<label class="py-3 pl-5">
							<span class="sr-only">
								{t('tx.select.row', { description: tx.description || t('tx.noDescription') })}
							</span>
							<input
								type="checkbox"
								disabled={!!tx.transferId ||
									(!selected.has(tx.id) && selected.size >= MAX_RUN_LINES)}
								checked={selected.has(tx.id)}
								onchange={(e) =>
									e.currentTarget.checked ? selected.add(tx.id) : selected.delete(tx.id)}
							/>
						</label>
					{/if}
					<a
						href={resolve('/(app)/transactions/[transactionId]', { transactionId: tx.id })}
						class="flex min-w-0 flex-1 items-center gap-3 px-5 py-3"
					>
						{#if tx.transferId && !tx.categoryId}
							<HueIcon icon={ArrowLeftRightIcon} hue="slate" />
						{:else}
							<CategoryIcon categoryId={tx.categoryId} />
						{/if}
						<div class="flex min-w-0 flex-1 flex-col gap-0.5">
							<span class="truncate font-medium">
								{tx.description || t('tx.noDescription')}
							</span>
							<span class="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
								<span class="shrink-0">{formatDate(tx.date + 'T00:00:00')}</span>
								{#if !accountId && accountById.has(tx.accountId)}
									<!-- the icon says it on a phone: the category needs the room -->
									<span class="hidden sm:inline">·</span>
									<span class="shrink-0 sm:hidden">
										<AccountBadge account={accountById.get(tx.accountId)!} iconOnly />
									</span>
									<span class="hidden min-w-0 sm:inline-flex">
										<AccountBadge account={accountById.get(tx.accountId)!} />
									</span>
								{/if}
								{#if tx.categoryId && categoryName.has(tx.categoryId)}
									<span class="truncate">
										<span class="hidden sm:inline">·&nbsp;</span>{categoryName.get(tx.categoryId)}
									</span>
								{/if}
							</span>
							<span class="flex flex-wrap gap-1">
								{#if tx.transferId}<Badge variant="outline">{t('tx.transfer')}</Badge>{/if}
								{#if tx.categoryId && tx.categorySource && tx.categorySource !== 'user'}
									<Badge variant="outline" title={t(`review.source.${tx.categorySource}`)}>
										{tx.categorySource === 'rule' ? t('review.source.rule') : t('tx.auto')}
									</Badge>
								{/if}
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
						<span class={['font-medium tabular-nums', amount > 0n && 'text-positive']}>
							{formatMoney(amount, tx.amount.currency)}
						</span>
					</a>
					{#if tx.tags.length > 0}
						<span class="flex w-full flex-wrap gap-1 px-5 pb-3">
							{#each tx.tags as tag (tag)}
								<Button
									class="max-w-full"
									size="sm"
									variant="outline"
									aria-label={t('tx.tag.only', { tag })}
									onclick={() => navigate({ ...filters, tag })}
								>
									<span class="truncate">#{tag}</span>
								</Button>
							{/each}
						</span>
					{/if}
				</div>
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
