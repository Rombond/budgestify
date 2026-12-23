<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge, type BadgeVariant } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS, today, type Transaction } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import {
		dueActions,
		groupByDate,
		isMonth,
		monthOf,
		monthWindow,
		overdueWindow,
		addDays,
		shiftMonth,
		type DueItem,
		type DueState,
		type RecurringCharge
	} from '#lib/ledger/recurring.js';
	import { request, type Result } from '#lib/ledger/request.js';
	import ChevronLeftIcon from '@lucide/svelte/icons/chevron-left';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	/** Days before a Due item's date and after its grace period of the recent lines offered to settle it. */
	const RECENT_MARGIN_DAYS = 14;

	type Suggestion = { transaction: Transaction; score: number };

	const STATE_VARIANT: Record<DueState, BadgeVariant> = {
		upcoming: 'outline',
		due: 'default',
		overdue: 'destructive',
		matched: 'secondary',
		skipped: 'ghost'
	};

	const month = $derived.by(() => {
		const m = page.url.searchParams.get('month') ?? '';
		return isMonth(m) ? m : monthOf(today());
	});
	const chargeId = $derived(page.url.searchParams.get('charge') ?? '');
	const householdId = $derived(households.selected?.id);

	let items = $state<DueItem[] | null>(null);
	// overdue Due items of the months before
	let overdue = $state<DueItem[]>([]);
	let charges = $state<RecurringCharge[] | null>(null);
	let error = $state('');
	let actionError = $state('');
	let busy = $state(false);
	// bumped to reload the list after an action
	let version = $state(0);

	// the item whose match panel is open, by `${chargeId}/${date}`
	let open = $state('');
	let suggestions = $state<Suggestion[] | null>(null);
	let recent = $state<Transaction[] | null>(null);
	let manualId = $state('');

	// a Due item does not say its category: its charge does
	const categoryOf = $derived(new Map(charges?.map((c) => [c.id, c.categoryId])));
	const groups = $derived(groupByDate(items ?? []));
	// an item of the month before still in its grace period is in the month's list already
	const olderOverdue = $derived(overdue.filter((o) => !items?.some((i) => key(i) === key(o))));
	// the month and filter of the items shown
	let shown = '';

	function go(next: { month?: string; charge?: string }) {
		// a local copy, not reactive state
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const p = new URLSearchParams(page.url.searchParams.toString());
		const set = (k: string, v: string | undefined) => (v ? p.set(k, v) : p.delete(k));
		if (next.month !== undefined) set('month', next.month);
		if (next.charge !== undefined) set('charge', next.charge);
		const s = p.toString();
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query
		void goto(`${resolve('/(app)/recurring/upcoming')}${s ? `?${s}` : ''}`, {
			replace: true
		});
	}

	// a charge of the previous Household is not in the next one: drop the filter
	let previous: string | undefined | null = null;
	$effect(() => {
		const id = householdId;
		if (!households.loaded) return;
		if (previous !== null && previous !== id && untrack(() => chargeId)) go({ charge: '' });
		previous = id;
	});

	// the charges of the filter
	$effect(() => {
		if (!households.loaded) return;
		const hh = householdId;
		let stale = false;
		charges = null;
		void request(
			api.GET('/recurring-charges', { params: { query: hh ? { householdId: hh } : {} } })
		).then((res) => {
			if (!stale) charges = res.ok ? res.data : [];
		});
		return () => {
			stale = true;
		};
	});

	$effect(() => {
		if (!households.loaded) return;
		// one charge is filtered by itself (its Household follows); otherwise the picked Household
		const scope: { householdId?: string; chargeId?: string } = chargeId
			? { chargeId }
			: householdId
				? { householdId }
				: {};
		const view = `${month}|${chargeId}|${householdId ?? ''}`;
		void version;
		let stale = false;
		error = '';
		untrack(() => {
			open = '';
			// another month or filter starts blank; a reload after an action keeps the list while it loads
			if (view !== shown) {
				items = null;
				overdue = [];
			}
		});
		const list = (w: { from: string; to: string }) =>
			request(api.GET('/due-items', { params: { query: { ...w, ...scope } } }));
		void Promise.all([list(monthWindow(month)), list(overdueWindow(month))]).then(([cur, old]) => {
			if (stale) return;
			shown = view;
			if (cur.ok) items = cur.data;
			else {
				items = [];
				error = cur.message;
			}
			overdue = old.ok ? old.data.filter((it) => it.state === 'overdue') : [];
		});
		return () => {
			stale = true;
		};
	});

	const key = (it: DueItem) => `${it.chargeId}/${it.date}`;
	const panelId = (it: DueItem) => key(it).replace(/[^\w-]/g, '-');
	const path = (it: DueItem) => ({ params: { path: { chargeId: it.chargeId, date: it.date } } });

	async function togglePanel(it: DueItem) {
		const k = key(it);
		if (open === k) {
			open = '';
			return;
		}
		open = k;
		suggestions = null;
		recent = null;
		manualId = '';
		const charge = charges?.find((c) => c.id === it.chargeId);
		// a Shared charge is settled by lines Shared with its Household
		const hh = charge?.shared ? charge.householdId : undefined;
		const [sug, tx] = await Promise.all([
			request(api.GET('/recurring-charges/{chargeId}/due-items/{date}/suggestions', path(it))),
			request(
				api.GET('/transactions', {
					params: {
						query: {
							limit: 50,
							from: addDays(it.date, -RECENT_MARGIN_DAYS),
							to: addDays(it.graceEnd, RECENT_MARGIN_DAYS),
							...(hh ? { householdId: hh } : {})
						}
					}
				})
			)
		]);
		if (open !== k) return;
		suggestions = sug.ok ? sug.data : [];
		// only the lines that could settle it: owned like the charge, same currency and sign, not a Transfer leg
		const negative = minorOf(it.amount) < 0n;
		const owned = (x: Transaction) =>
			!charge ||
			(charge.shared
				? x.shared && x.householdId === charge.householdId
				: !x.shared && x.ownerUserId === charge.ownerUserId);
		recent = tx.ok
			? tx.data.transactions.filter(
					(x) =>
						owned(x) &&
						x.amount.currency === it.amount.currency &&
						minorOf(x.amount) < 0n === negative &&
						!x.transferId
				)
			: [];
	}

	/** Runs an action; a 409 or 404 means the list is stale, so it is reloaded with an explanation. */
	async function act(call: Promise<Result<DueItem>>, done: string) {
		busy = true;
		actionError = '';
		const res = await call;
		busy = false;
		if (res.ok) {
			toast.success(done);
			open = '';
		} else if (res.code === 'conflict') actionError = t('due.error.conflict');
		else if (res.code === 'not_found') actionError = t('due.error.not_found');
		else if (res.code === 'bad_request') actionError = t('due.error.bad_request');
		else actionError = res.message;
		if (res.ok || res.code === 'conflict' || res.code === 'not_found') version++;
	}

	function match(it: DueItem, transactionId: string) {
		const id = transactionId.trim();
		if (!id) return;
		void act(
			request(
				api.PUT('/recurring-charges/{chargeId}/due-items/{date}/match', {
					...path(it),
					body: { transactionId: id }
				})
			),
			t('due.matched')
		);
	}

	function run(it: DueItem, action: 'unmatch' | 'skip' | 'unskip') {
		const p = path(it);
		const call =
			action === 'unmatch'
				? api.DELETE('/recurring-charges/{chargeId}/due-items/{date}/match', p)
				: action === 'skip'
					? api.PUT('/recurring-charges/{chargeId}/due-items/{date}/skip', p)
					: api.DELETE('/recurring-charges/{chargeId}/due-items/{date}/skip', p);
		const done =
			action === 'unmatch'
				? t('due.unmatched')
				: action === 'skip'
					? t('due.skipped')
					: t('due.unskipped');
		void act(request(call), done);
	}

	const day = (d: string) => formatDate(`${d}T00:00:00`, { dateStyle: 'full' });
	const short = (d: string) => formatDate(`${d}T00:00:00`);
	const monthLabel = $derived(
		formatDate(`${month}-01T00:00:00`, { month: 'long', year: 'numeric' })
	);
</script>

<svelte:head>
	<title>{pageTitle(t('due.title'))}</title>
</svelte:head>

{#snippet txRow(it: DueItem, tx: Transaction, score?: number)}
	<li class="flex items-center gap-3 py-2 text-sm">
		<div class="min-w-0 flex-1">
			<p class="truncate">{tx.description || t('tx.noDescription')}</p>
			<p class="text-xs text-muted-foreground">
				{short(tx.date)}{#if score !== undefined}&nbsp;· {t('due.score', { score })}{/if}
			</p>
		</div>
		<span class="tabular-nums">{formatMoney(minorOf(tx.amount), tx.amount.currency)}</span>
		<Button
			size="sm"
			variant="outline"
			disabled={busy}
			aria-label={t('due.pickLabel', {
				description: tx.description || t('tx.noDescription'),
				amount: formatMoney(minorOf(tx.amount), tx.amount.currency),
				date: short(tx.date)
			})}
			onclick={() => match(it, tx.id)}
		>
			{t('due.pick')}
		</Button>
	</li>
{/snippet}

{#snippet itemRow(it: DueItem)}
	<div class="flex flex-col gap-3 px-5 py-4">
		<div class="flex flex-wrap items-center gap-3">
			<CategoryIcon categoryId={categoryOf.get(it.chargeId)} />
			<div class="min-w-0 flex-1">
				<a
					class="font-medium hover:underline"
					href={resolve('/(app)/recurring/[chargeId]', { chargeId: it.chargeId })}
				>
					{it.chargeName}
				</a>
				<p class="text-xs text-muted-foreground">
					{t('due.graceEnd', { date: short(it.graceEnd) })}
				</p>
			</div>
			<Badge variant={STATE_VARIANT[it.state]}>{t(`due.state.${it.state}`)}</Badge>
			<span class="font-medium tabular-nums">
				{formatMoney(minorOf(it.amount), it.amount.currency)}
			</span>
		</div>
		<div class="flex flex-wrap gap-2">
			{#if it.transactionId}
				<Button
					size="sm"
					variant="ghost"
					href={resolve('/(app)/transactions/[transactionId]', {
						transactionId: it.transactionId
					})}
				>
					{t('due.viewTransaction')}
				</Button>
			{/if}
			{#each dueActions(it.state) as action (action)}
				{#if action === 'match'}
					<Button
						size="sm"
						variant={open === key(it) ? 'secondary' : 'outline'}
						aria-expanded={open === key(it)}
						aria-controls={`match-${panelId(it)}`}
						aria-label={t('due.matchLabel', { name: it.chargeName, date: short(it.date) })}
						disabled={busy}
						onclick={() => togglePanel(it)}
					>
						{t('due.match')}
					</Button>
				{:else}
					<Button
						size="sm"
						variant="outline"
						disabled={busy}
						aria-label={t(`due.${action}Label`, { name: it.chargeName, date: short(it.date) })}
						onclick={() => run(it, action)}
					>
						{t(`due.${action}`)}
					</Button>
				{/if}
			{/each}
		</div>

		{#if open === key(it)}
			<div id={`match-${panelId(it)}`} class="flex flex-col gap-4 rounded-xl bg-muted/40 p-4">
				<div>
					<h3 class="text-sm font-medium">{t('due.suggestions')}</h3>
					{#if suggestions === null}
						<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
					{:else if suggestions.length === 0}
						<p class="text-sm text-muted-foreground">{t('due.noSuggestions')}</p>
					{:else}
						<ul class="divide-y">
							{#each suggestions as s (s.transaction.id)}
								{@render txRow(it, s.transaction, s.score)}
							{/each}
						</ul>
					{/if}
				</div>
				<div>
					<h3 class="text-sm font-medium">{t('due.recent')}</h3>
					{#if recent === null}
						<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
					{:else if recent.length === 0}
						<p class="text-sm text-muted-foreground">{t('due.noRecent')}</p>
					{:else}
						<ul class="max-h-72 divide-y overflow-y-auto">
							{#each recent as tx (tx.id)}
								{@render txRow(it, tx)}
							{/each}
						</ul>
					{/if}
				</div>
				<form
					class="flex gap-2"
					onsubmit={(e) => {
						e.preventDefault();
						match(it, manualId);
					}}
				>
					<Input
						aria-label={t('due.byId')}
						placeholder={t('due.byId')}
						maxlength={191}
						bind:value={manualId}
					/>
					<Button type="submit" variant="outline" disabled={busy || !manualId.trim()}>
						{t('due.match')}
					</Button>
				</form>
			</div>
		{/if}
	</div>
{/snippet}

<header class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<h1 class="text-3xl font-semibold tracking-tight">{t('due.title')}</h1>
	<Button variant="outline" href={resolve('/(app)/recurring')}>{t('recurring.title')}</Button>
</header>

<div class="mb-4 flex flex-wrap items-center gap-2">
	<Button
		variant="ghost"
		size="icon"
		aria-label={t('due.previous')}
		onclick={() => go({ month: shiftMonth(month, -1) })}
	>
		<ChevronLeftIcon />
	</Button>
	<span class="min-w-40 text-center font-medium capitalize" aria-live="polite">{monthLabel}</span>
	<Button
		variant="ghost"
		size="icon"
		aria-label={t('due.next')}
		onclick={() => go({ month: shiftMonth(month, 1) })}
	>
		<ChevronRightIcon />
	</Button>
	<select
		class="{SELECT_CLASS} sm:ml-auto sm:w-64"
		aria-label={t('recurring.title')}
		value={chargeId}
		onchange={(e) => go({ charge: e.currentTarget.value })}
	>
		<option value="">{t('due.allCharges')}</option>
		{#if chargeId && charges && !charges.some((c) => c.id === chargeId)}
			<option value={chargeId}>{t('recurring.archived')}</option>
		{/if}
		{#each charges ?? [] as c (c.id)}
			<option value={c.id}>{c.name}</option>
		{/each}
	</select>
</div>

<FormError message={error} />
<FormError message={actionError} />

{#if items}
	{#if olderOverdue.length}
		<section class="mb-6 space-y-2">
			<h2 class="px-1 text-sm font-medium text-destructive">{t('due.overdue')}</h2>
			<Card.Root class="gap-0 divide-y overflow-hidden py-0">
				{#each olderOverdue as it (key(it))}
					{@render itemRow(it)}
				{/each}
			</Card.Root>
		</section>
	{/if}
	{#if groups.length === 0 && !error}
		<p class="text-sm text-muted-foreground">{t('due.empty')}</p>
	{/if}
	<div class="flex flex-col gap-6">
		{#each groups as g (g.date)}
			<section class="space-y-2">
				<h2 class="px-1 text-sm font-medium text-muted-foreground">{day(g.date)}</h2>
				<Card.Root class="gap-0 divide-y overflow-hidden py-0">
					{#each g.items as it (key(it))}
						{@render itemRow(it)}
					{/each}
				</Card.Root>
			</section>
		{/each}
	</div>
{:else}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
