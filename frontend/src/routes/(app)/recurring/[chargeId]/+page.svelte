<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import ChargeForm from '#lib/components/app/charge-form.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import HistoryList from '#lib/components/app/history-list.svelte';
	import PriceChange from '#lib/components/app/price-change.svelte';
	import SharingOverride from '#lib/components/app/sharing-override.svelte';
	import { ruleText } from '#lib/components/app/rule-text.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import {
		loadAccounts,
		loadCategories,
		loadMembers,
		type Account,
		type AuditEntry
	} from '#lib/ledger/data.js';
	import { optionPath } from '#lib/ledger/categories.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { inputOfCharge, type RecurringCharge } from '#lib/ledger/recurring.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';
	import type { PageProps } from './$types';

	let { params }: PageProps = $props();

	let charge = $state<RecurringCharge | null>(null);
	let accounts = $state<Account[]>([]);
	let history = $state<AuditEntry[]>([]);
	let names = $state(new Map<string, string>());
	let error = $state('');
	let actionError = $state('');
	let confirming = $state(false);
	let busy = $state(false);
	// bumped to reload after an archive change (the form restarts from the saved charge)
	let version = $state(0);

	async function load(id: string, isStale: () => boolean) {
		const path = { params: { path: { chargeId: id } } };
		const [one, all, hist] = await Promise.all([
			request(api.GET('/recurring-charges/{chargeId}', path)),
			loadAccounts(),
			request(api.GET('/recurring-charges/{chargeId}/history', path))
		]);
		if (isStale()) return;
		if (!one.ok) {
			charge = null;
			history = [];
			error = one.message;
			return;
		}
		if (all.ok) accounts = all.data;
		if (hist.ok) history = hist.data;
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
		if (cats.ok) for (const c of cats.data) map.set(c.id, optionPath(c));
		names = map;
		charge = one.data;
	}

	$effect(() => {
		const id = params.chargeId;
		const reload = version > 0;
		let stale = false;
		error = '';
		actionError = '';
		confirming = false;
		// another charge starts blank; a reload keeps the page while it loads
		untrack(() => {
			if (!reload || charge?.id !== id) {
				charge = null;
				history = [];
			}
		});
		void load(id, () => stale);
		return () => {
			stale = true;
		};
	});

	const dueHref = $derived(
		`${resolve('/(app)/recurring/upcoming')}?charge=${encodeURIComponent(params.chargeId)}`
	);
	// the owner of a charge, or the creator of a Shared one (its create entry), may change its Account and sharing
	const mayRestructure = $derived.by(() => {
		const me = session.user?.id;
		if (!charge || !me) return false;
		if (!charge.shared) return charge.ownerUserId === me;
		return history.some(
			(e) => e.action === 'create' && e.entityType === 'recurring_charge' && e.actorId === me
		);
	});

	const editable = $derived(accounts.filter((a) => !a.archived || a.id === charge?.accountId));

	function saved() {
		toast.success(t('recurring.saved'));
		void goto(resolve('/(app)/recurring'));
	}

	async function setArchived(archived: boolean) {
		if (!charge) return;
		const c = charge;
		busy = true;
		actionError = '';
		const res = await request(
			api.PUT('/recurring-charges/{chargeId}', {
				params: { path: { chargeId: c.id } },
				body: inputOfCharge(c, archived)
			})
		);
		busy = false;
		if (!res.ok) {
			actionError = res.message;
			return;
		}
		toast.success(archived ? t('recurring.archivedToast') : t('recurring.unarchivedToast'));
		version++;
	}

	async function remove() {
		if (!charge) return;
		busy = true;
		actionError = '';
		const res = await request(
			api.DELETE('/recurring-charges/{chargeId}', {
				params: { path: { chargeId: charge.id } }
			})
		);
		busy = false;
		if (!res.ok) {
			actionError = res.message;
			confirming = false;
			return;
		}
		toast.success(t('recurring.deleted'));
		void goto(resolve('/(app)/recurring'));
	}
</script>

<svelte:head>
	<title>{pageTitle(charge?.name ?? t('recurring.edit'))}</title>
</svelte:head>

<h1 class="mb-2 text-3xl font-semibold tracking-tight">{charge?.name ?? t('recurring.edit')}</h1>
<FormError message={error} />

{#if charge}
	<div class="mb-6 flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
		<span>{ruleText(charge.schedule)}</span>
		{#if charge.archived}<Badge variant="outline">{t('recurring.archived')}</Badge>{/if}
		<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query -->
		<a class="text-primary underline-offset-4 hover:underline" href={dueHref}>
			{t('recurring.dueItems')}
		</a>
	</div>
	<div
		class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]"
	>
		<div class="flex flex-col gap-6">
			<PriceChange {charge} onchanged={() => version++} />
			<Card.Root class="rounded-2xl border-none shadow-sm">
				<Card.Content class="flex flex-col gap-4">
					{#key `${charge.id}:${charge.updatedAt}`}
						<ChargeForm accounts={editable} {charge} {mayRestructure} onsaved={saved} />
					{/key}

					{#if !charge.archived && minorOf(charge.amount) > 0n}
						<p class="text-sm text-muted-foreground">{t('recurring.incomeEndHint')}</p>
					{/if}
					<FormError message={actionError} />
					<div class="flex flex-wrap items-center gap-2 border-t pt-4">
						{#if confirming}
							<span class="text-sm">{t('recurring.confirmDelete')}</span>
							<Button variant="destructive" disabled={busy} onclick={remove}>
								{t('recurring.delete')}
							</Button>
							<Button variant="ghost" onclick={() => (confirming = false)}>
								{t('common.cancel')}
							</Button>
						{:else}
							<Button
								variant="outline"
								disabled={busy}
								onclick={() => setArchived(!charge?.archived)}
							>
								{charge.archived ? t('recurring.unarchive') : t('recurring.archive')}
							</Button>
							<Button variant="outline" onclick={() => (confirming = true)}>
								{t('recurring.delete')}
							</Button>
						{/if}
					</div>
				</Card.Content>
			</Card.Root>
		</div>
		<div class="flex flex-col gap-6">
			{#if charge.shared && charge.householdId}
				{#key charge.id}
					<SharingOverride
						householdId={charge.householdId}
						trip={households.list.find((h) => h.id === charge?.householdId)?.kind === 'trip'}
						chargeId={charge.id}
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
