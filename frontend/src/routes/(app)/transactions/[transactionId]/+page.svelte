<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import EntryForm from '#lib/components/app/entry-form.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import HistoryList from '#lib/components/app/history-list.svelte';
	import LinkTransfer from '#lib/components/app/link-transfer.svelte';
	import SharingOverride from '#lib/components/app/sharing-override.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import {
		loadAccounts,
		loadCategories,
		loadMembers,
		type Account,
		type AuditEntry,
		type Transaction
	} from '#lib/ledger/data.js';
	import { optionPath } from '#lib/ledger/categories.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { signOf, similarLines } from '#lib/ledger/review.js';
	import { announceRun, createRun } from '#lib/ledger/runs.js';
	import { prefillQuery } from '#lib/ledger/rules.js';
	import { session } from '#lib/session.svelte.js';
	import type { PageProps } from './$types';

	let { params }: PageProps = $props();

	let tx = $state<Transaction | null>(null);
	let accounts = $state<Account[]>([]);
	let history = $state<AuditEntry[]>([]);
	let names = $state(new Map<string, string>());
	let isAdmin = $state(false);
	let error = $state('');
	let actionError = $state('');
	let confirming = $state(false);
	let busy = $state(false);
	let linking = $state(false);

	async function load(id: string, isStale: () => boolean) {
		const [one, all, hist] = await Promise.all([
			request(
				api.GET('/transactions/{transactionId}', { params: { path: { transactionId: id } } })
			),
			loadAccounts(),
			request(
				api.GET('/transactions/{transactionId}/history', {
					params: { path: { transactionId: id } }
				})
			)
		]);
		if (isStale()) return;
		if (!one.ok) {
			error = one.message;
			return;
		}
		if (all.ok) accounts = all.data;
		if (hist.ok) history = hist.data;
		// names for the history: the User, the Household's Members, the categories
		// built here, then assigned whole (not mutated afterwards)
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const map = new Map<string, string>();
		if (session.user) map.set(session.user.id, session.user.displayName);
		if (all.ok) for (const a of all.data) map.set(a.id, a.name);
		for (const h of households.list) map.set(h.id, h.name);
		const hh = one.data.householdId;
		const [members, cats] = await Promise.all([
			hh ? loadMembers(hh) : Promise.resolve(null),
			loadCategories(hh)
		]);
		if (isStale()) return;
		if (members?.ok) for (const m of members.data) map.set(m.userId, m.displayName);
		isAdmin = Boolean(
			members?.ok && members.data.some((m) => m.userId === session.user?.id && m.role === 'admin')
		);
		if (cats.ok) for (const c of cats.data) map.set(c.id, optionPath(c));
		names = map;
		tx = one.data;
	}

	$effect(() => {
		const id = params.transactionId;
		let stale = false;
		tx = null;
		similar = null;
		linking = page.url.searchParams.has('link');
		error = '';
		void load(id, () => stale);
		return () => {
			stale = true;
		};
	});

	// the rules page reads the prefill from the query; the path is resolved first
	const ruleHref = (l: Transaction) =>
		`${resolve('/(app)/settings/rules')}?${prefillQuery(
			l,
			accounts.find((a) => a.id === l.accountId),
			session.user?.id
		)}`;

	// the Transactions list filtered on one of the line's tags (issue #152)
	const tagHref = (tag: string) =>
		`${resolve('/(app)/transactions')}?${new URLSearchParams({ tag }).toString()}`;

	const trip = $derived(households.list.find((h) => h.id === tx?.householdId)?.kind === 'trip');
	// a Shared line (not a Transfer or a Personal charge) has a Split rule override; a trip's joint-Account line
	// may also name its payer, which only its recorder or a Household admin sets
	// (on a home Household's joint Account a line moves no balance, so an override would change nothing)
	const sharing = $derived(
		Boolean(tx?.shared && tx.householdId && !tx.transferId && !tx.personalChargeUserId) &&
			(trip || !accounts.some((a) => a.id === tx?.accountId && a.householdId))
	);
	const payerAllowed = $derived(
		trip &&
			accounts.some((a) => a.id === tx?.accountId && a.householdId) &&
			(isAdmin ||
				history.some(
					(e) =>
						e.action === 'create' &&
						e.entityType === 'transaction' &&
						e.actorId === session.user?.id
				))
	);

	const editable = $derived(accounts.filter((a) => !a.archived || a.id === tx?.accountId));

	/** Back to the line's Account, or to the Transactions when that Account is another Member's (not visible). */
	function back(accountId: string) {
		if (accounts.some((a) => a.id === accountId)) {
			void goto(resolve('/(app)/accounts/[accountId]', { accountId }));
		} else {
			void goto(resolve('/(app)/transactions'));
		}
	}

	// after a new category: offer it to the other uncategorised lines of the same Merchant
	let similar = $state<{ count: number; more: boolean; line: Transaction } | null>(null);
	let always = $state(false);
	const SIMILAR_LIMIT = 200;

	async function saved(updated: Transaction) {
		toast.success(t('tx.saved'));
		if (updated.categoryId && updated.categoryId !== tx?.categoryId && updated.merchantKey) {
			const res = await request(
				api.GET('/transactions', {
					params: {
						query: {
							merchantKey: updated.merchantKey,
							uncategorised: true,
							limit: SIMILAR_LIMIT,
							...(updated.householdId ? { householdId: updated.householdId } : {})
						}
					}
				})
			);
			if (res.ok) {
				const count = similarLines(res.data.transactions, updated).length;
				if (count > 0) {
					similar = { count, more: !!res.data.nextCursor, line: updated };
					return;
				}
			}
		}
		back(updated.accountId);
	}

	async function applySimilar() {
		if (!similar) return;
		const line = similar.line;
		busy = true;
		actionError = '';
		const res = await createRun({
			mode: 'groups',
			groups: [
				{
					merchantKey: line.merchantKey!,
					sign: signOf(line.amount),
					categoryId: line.categoryId!,
					...(always ? { createRule: true } : {})
				}
			]
		});
		busy = false;
		if (!res.ok) {
			actionError = res.message;
			return;
		}
		announceRun(res.data, () => {});
		similar = null;
		back(line.accountId);
	}

	const automatic = $derived(
		!!tx?.categoryId && ['learned', 'connector', 'builtin'].includes(tx.categorySource ?? '')
	);

	/** The category Budgestify gave is right: it becomes the User's, and the next lines learn from it. */
	async function confirmCategory() {
		if (!tx?.categoryId) return;
		busy = true;
		actionError = '';
		const res = await createRun({
			mode: 'lines',
			transactionIds: [tx.id],
			categoryId: tx.categoryId,
			replaceAutomatic: true
		});
		busy = false;
		if (!res.ok) actionError = res.message;
		else tx = { ...tx, categorySource: 'user' };
	}

	async function unlink() {
		if (!tx) return;
		busy = true;
		actionError = '';
		const res = await request(
			api.DELETE('/transactions/{transactionId}/transfer-link', {
				params: { path: { transactionId: tx.id } }
			})
		);
		busy = false;
		if (!res.ok) {
			actionError = res.message;
			return;
		}
		toast.success(t('tx.unlinked'));
		void load(tx.id, () => false);
	}

	async function remove() {
		if (!tx) return;
		busy = true;
		actionError = '';
		const res = await request(
			api.DELETE('/transactions/{transactionId}', {
				params: { path: { transactionId: tx.id } }
			})
		);
		busy = false;
		if (!res.ok) {
			actionError = res.message;
			confirming = false;
			return;
		}
		toast.success(t('tx.deleted'));
		back(tx.accountId);
	}
</script>

<svelte:head>
	<title>{pageTitle(t('tx.title'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('tx.title')}</h1>
<FormError message={error} />

{#if tx}
	<div
		class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]"
	>
		<div class="flex flex-col gap-6">
			{#if similar}
				<Card.Root class="" role="region" aria-labelledby="similar-q">
					<Card.Content class="flex flex-col gap-3">
						<p id="similar-q" class="font-medium">
							{similar.more
								? t('tx.similar.questionMore', { count: similar.count })
								: t('tx.similar.question', { count: similar.count })}
						</p>
						<label class="flex items-center gap-2 text-sm">
							<input type="checkbox" bind:checked={always} disabled={busy} />
							{t('review.always')}
						</label>
						<FormError message={actionError} />
						<div class="flex gap-2">
							<Button disabled={busy} onclick={applySimilar}>{t('tx.similar.apply')}</Button>
							<Button variant="ghost" disabled={busy} onclick={() => back(similar!.line.accountId)}>
								{t('tx.similar.no')}
							</Button>
						</div>
					</Card.Content>
				</Card.Root>
			{/if}
			<Card.Root>
				<Card.Content class="flex flex-col gap-4">
					{#if tx.transferId}
						<p class="text-sm text-muted-foreground">
							{t('tx.transferReadOnly', {
								amount: formatMoney(minorOf(tx.amount), tx.amount.currency)
							})}
						</p>
					{:else}
						{#if automatic}
							<div
								class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-muted/60 p-3 text-sm"
							>
								<p>{t('tx.auto.hint', { category: names.get(tx.categoryId!) ?? '' })}</p>
								<Button size="sm" variant="outline" disabled={busy} onclick={confirmCategory}>
									{t('tx.auto.confirm')}
								</Button>
							</div>
						{/if}
						{#key tx.id}
							<EntryForm accounts={editable} transaction={tx} onsaved={saved} />
						{/key}
					{/if}

					{#if tx.bankDescription && tx.bankDescription !== tx.description}
						<div class="text-sm">
							<p class="text-muted-foreground">{t('tx.bankDescription')}</p>
							<p class="break-words">{tx.bankDescription}</p>
						</div>
					{/if}

					{#if tx.tags.length > 0}
						<div class="flex flex-wrap gap-1" role="group" aria-label={t('tx.field.tags')}>
							{#each tx.tags as tag (tag)}
								<Button
									size="sm"
									variant="outline"
									href={tagHref(tag)}
									aria-label={t('tx.tag.only', { tag })}
								>
									#{tag}
								</Button>
							{/each}
						</div>
					{/if}

					{#if linking && !tx.transferId}
						<LinkTransfer
							transaction={tx}
							{accounts}
							onlinked={() => {
								linking = false;
								void load(params.transactionId, () => false);
							}}
						/>
					{/if}

					<FormError message={actionError} />
					<div class="flex flex-wrap items-center gap-2 border-t pt-4">
						{#if confirming}
							<span class="text-sm">
								{tx.transferId ? t('tx.confirmDeleteTransfer') : t('tx.confirmDelete')}
							</span>
							<Button variant="destructive" disabled={busy} onclick={remove}>
								{t('tx.delete')}
							</Button>
							<Button variant="ghost" onclick={() => (confirming = false)}>
								{t('common.cancel')}
							</Button>
						{:else}
							<Button variant="outline" onclick={() => (confirming = true)}>
								{t('tx.delete')}
							</Button>
							{#if tx.transferId}
								<Button variant="outline" disabled={busy} onclick={unlink}>
									{t('tx.unlinkTransfer')}
								</Button>
							{:else}
								<Button
									variant="outline"
									aria-expanded={linking}
									onclick={() => (linking = !linking)}
								>
									{t('tx.link.open')}
								</Button>
								<Button variant="outline" href={ruleHref(tx)}>{t('rules.fromTransaction')}</Button>
							{/if}
						{/if}
					</div>
				</Card.Content>
			</Card.Root>
		</div>
		<div class="flex flex-col gap-6">
			{#if sharing && tx.householdId}
				{#key tx.id}
					<SharingOverride
						householdId={tx.householdId}
						{trip}
						transactionId={tx.id}
						currency={tx.amount.currency}
						total={minorOf(tx.amount) < 0n ? -minorOf(tx.amount) : minorOf(tx.amount)}
						{payerAllowed}
					/>
				{/key}
			{/if}

			<section class="space-y-3">
				<h2 class="text-lg font-semibold">{t('history.title')}</h2>
				<HistoryList entries={history} {names} />
			</section>
		</div>
	</div>
{:else if !error}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{/if}
