<script lang="ts">
	import ProjectionCard from '#lib/components/app/projection-card.svelte';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import AccountBankBalance from '#lib/components/app/account-bank-balance.svelte';
	import AccountBadge from '#lib/components/app/account-badge.svelte';
	import AccountEdit from '#lib/components/app/account-edit.svelte';
	import AccountMove from '#lib/components/app/account-move.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import HistoryList from '#lib/components/app/history-list.svelte';
	import InvestmentPanel from '#lib/components/app/investment-panel.svelte';
	import TransactionList from '#lib/components/app/transaction-list.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import {
		loadAccounts,
		loadCategoryGroups,
		loadMembers,
		type Account,
		type AuditEntry,
		type CategoryGroup
	} from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';
	import type { PageProps } from './$types';

	let { params }: PageProps = $props();

	let accounts = $state<Account[]>([]);
	let account = $state<Account | null>(null);
	let categories = $state<CategoryGroup[]>([]);
	let error = $state('');
	let history = $state<AuditEntry[] | null>(null);
	let historyError = $state('');
	let names = $state(new Map<string, string>());
	let editing = $state(false);
	// a joint Account is edited by its Household's admins only (ADR 0004)
	let canEdit = $state(false);
	// bumped to reload the page's data after the Account changed owner (its category trees change)
	let reloadKey = $state(0);

	$effect(() => {
		const id = params.accountId;
		void reloadKey;
		// the Households name the category trees; wait for them
		if (!households.loaded) return;
		const known = households.list;
		let stale = false;
		account = null;
		history = null;
		historyError = '';
		error = '';
		void (async () => {
			const res = await request(
				api.GET('/accounts/{accountId}', { params: { path: { accountId: id } } })
			);
			if (stale) return;
			if (!res.ok) {
				error = res.message;
				return;
			}
			account = res.data;
			const me = session.user?.id;
			const jointOf = res.data.householdId;
			canEdit = !jointOf;
			if (jointOf) {
				void loadMembers(jointOf).then((m) => {
					if (!stale) canEdit = m.ok && m.data.some((x) => x.userId === me && x.role === 'admin');
				});
			}
			// a joint Account's lines use its Household's tree; a personal Account's lines the personal tree, or the
			// tree of a Household they are Shared with
			const hh = res.data.householdId;
			const trees = hh
				? [{ householdId: hh, label: known.find((h) => h.id === hh)?.name ?? '' }]
				: [
						{ label: t('shell.personal') },
						...known.map((h) => ({ householdId: h.id, label: h.name }))
					];
			const [groups, all] = await Promise.all([loadCategoryGroups(trees), loadAccounts()]);
			if (stale) return;
			categories = groups;
			if (all.ok) accounts = all.data;
		})();
		return () => {
			stale = true;
		};
	});

	// the header's balance after a change the page itself made (an Operation)
	async function refreshAccount() {
		const id = params.accountId;
		const res = await request(
			api.GET('/accounts/{accountId}', { params: { path: { accountId: id } } })
		);
		if (res.ok && params.accountId === id) account = res.data;
	}

	async function showHistory() {
		const current = account;
		if (!current) return;
		const stale = () => account?.id !== current.id;
		historyError = '';
		const res = await request(
			api.GET('/accounts/{accountId}/history', { params: { path: { accountId: current.id } } })
		);
		if (stale()) return;
		if (!res.ok) {
			historyError = res.message;
			return;
		}
		// built here, then assigned whole (not mutated afterwards)
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const map = new Map<string, string>();
		if (session.user) map.set(session.user.id, session.user.displayName);
		for (const h of households.list) map.set(h.id, h.name);
		if (current.householdId) {
			const members = await loadMembers(current.householdId);
			if (stale()) return;
			if (members.ok) for (const m of members.data) map.set(m.userId, m.displayName);
		}
		names = map;
		history = res.data;
	}

	let deleting = $state(false);
	let deleteError = $state('');

	/** Only an Account nothing was ever recorded on can be deleted. */
	async function removeAccount() {
		if (!account) return;
		deleteError = '';
		const res = await request(
			api.DELETE('/accounts/{accountId}', { params: { path: { accountId: account.id } } })
		);
		deleting = false;
		if (!res.ok) {
			deleteError = res.status === 409 ? t('accounts.delete.used') : res.message;
			return;
		}
		toast.success(t('accounts.deleted'));
		await goto(resolve('/(app)/accounts'));
	}
</script>

<svelte:head>
	<title>{pageTitle(account?.name ?? t('nav.accounts'))}</title>
</svelte:head>

<a href={resolve('/(app)/accounts')} class="mb-4 inline-block text-sm text-muted-foreground">
	← {t('nav.accounts')}
</a>

<FormError message={error} />

{#if account}
	<header class="mb-6 flex flex-wrap items-start justify-between gap-3">
		<div class="space-y-1">
			<h1 class="flex items-center gap-3 text-3xl font-semibold tracking-tight">
				<AccountBadge {account} iconOnly size="md" />
				{account.name}
			</h1>
			<p class="pt-1 text-sm text-muted-foreground">{t('accounts.balance')}</p>
			<p
				class="text-4xl font-semibold tracking-tight tabular-nums {minorOf(account.balance) < 0n
					? 'text-destructive'
					: ''}"
			>
				{formatMoney(minorOf(account.balance), account.currency)}
				{#if account.balanceIncomplete}
					<Badge variant="outline" class="ml-2 align-middle" title={t('invest.incomplete.hint')}>
						{t('invest.incomplete')}
					</Badge>
				{/if}
			</p>
			<p class="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
				<Badge variant="secondary">{t(`accounts.type.${account.type}`)}</Badge>
				<Badge variant="outline">
					{account.householdId ? t('accounts.joint') : t('accounts.personal')}
				</Badge>
				{t('accounts.opening', {
					amount: formatMoney(minorOf(account.openingBalance), account.currency)
				})}
			</p>
			<AccountBankBalance
				{account}
				onaligned={(a) => {
					account = a;
					// the History gained a line
					history = null;
				}}
			/>
		</div>
		<div class="flex flex-wrap gap-2">
			{#if canEdit}
				<Button variant="outline" onclick={() => (editing = !editing)} aria-expanded={editing}>
					{t('accounts.edit')}
				</Button>
			{/if}
			{#if !account.archived}
				<Button
					variant="outline"
					href={`${resolve('/(app)/transactions/transfer')}?from=${encodeURIComponent(account.id)}`}
				>
					{t('transfer.title')}
				</Button>
				<Button
					href={`${resolve('/(app)/transactions/new')}?account=${encodeURIComponent(account.id)}`}
				>
					{t('tx.new')}
				</Button>
			{/if}
		</div>
	</header>

	{#if editing && canEdit}
		<AccountEdit
			{account}
			oncancel={() => (editing = false)}
			onsaved={(a) => {
				account = a;
				editing = false;
				// the History gained a line
				history = null;
			}}
		/>
		<div class="mb-6 flex flex-wrap items-center gap-2">
			<FormError message={deleteError} />
			{#if deleting}
				<Button variant="destructive" size="sm" onclick={removeAccount}>
					{t('accounts.delete.confirm')}
				</Button>
				<Button variant="ghost" size="sm" onclick={() => (deleting = false)}>
					{t('common.cancel')}
				</Button>
			{:else}
				<Button variant="ghost" size="sm" onclick={() => (deleting = true)}>
					{t('accounts.delete')}
				</Button>
			{/if}
		</div>
	{/if}

	<!-- wide: the lines on the left, what is about the Account beside them -->
	<div
		class="grid grid-cols-[minmax(0,1fr)] items-start gap-x-6 2xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] 2xl:grid-rows-[auto_1fr]"
	>
		{#if account.type !== 'investment' && !account.archived}
			<div class="2xl:col-start-2"><ProjectionCard accountId={account.id} /></div>
		{/if}
		<div class="2xl:col-start-1 2xl:row-span-2 2xl:row-start-1">
			{#if account.type === 'investment'}
				<InvestmentPanel {account} onchange={refreshAccount} />
				<h2 class="mt-8 mb-3 text-lg font-semibold">{t('nav.transactions')}</h2>
			{/if}
			<TransactionList accountId={account.id} {accounts} {categories} />
		</div>
		<div class="2xl:col-start-2 2xl:[&>:first-child]:mt-0">
			<AccountMove
				{account}
				onmoved={() => {
					editing = false;
					reloadKey++;
				}}
			/>

			<section class="mt-8 space-y-3">
				<h2 class="text-lg font-semibold">{t('history.title')}</h2>
				<FormError message={historyError} />
				{#if history}
					<HistoryList entries={history} {names} />
				{:else}
					<Button variant="outline" onclick={showHistory}>{t('history.show')}</Button>
				{/if}
			</section>
		</div>
	</div>
{:else if !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
