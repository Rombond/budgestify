<script lang="ts">
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import AccountBadge from '#lib/components/app/account-badge.svelte';
	import AccountAppearance from '#lib/components/app/account-appearance.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatDate, formatMoney } from '#lib/i18n/format.js';
	import { i18n, pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { regionCurrency } from '#lib/i18n/region.js';
	import { loadAccounts, loadMembers, SELECT_CLASS, type Account } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { knownCurrency, minorOf, parseAmount, toMoney } from '#lib/ledger/money.js';
	import { groupAccounts } from '#lib/ledger/groups.js';
	import { session } from '#lib/session.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import type { AccountIconName } from '#lib/ledger/account-icons.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	type AccountType = components['schemas']['AccountType'];
	const TYPES: AccountType[] = [
		'checking',
		'savings',
		'credit_card',
		'loan',
		'line_of_credit',
		'investment',
		'cash',
		'other'
	];

	let accounts = $state<Account[] | null>(null);
	let error = $state('');
	let formError = $state('');
	let showForm = $state(false);
	let busy = $state(false);
	let form = $state({
		name: '',
		type: 'checking' as AccountType,
		currency: regionCurrency(i18n.tag) || 'EUR',
		openingBalance: '0',
		joint: false,
		color: '',
		icon: ''
	});

	// the personal view shows personal Accounts; a Household adds its joint Accounts
	const visible = $derived(
		(accounts ?? []).filter((a) => !a.householdId || a.householdId === households.selected?.id)
	);

	const groups = $derived(groupAccounts(visible));

	// only a Household admin may create a joint Account (ADR 0004)
	let canJoint = $state(false);
	$effect(() => {
		const id = households.selected?.id;
		const me = session.user?.id;
		canJoint = false;
		if (!id || !me) return;
		let stale = false;
		void loadMembers(id).then((res) => {
			if (!stale && res.ok) canJoint = res.data.some((m) => m.userId === me && m.role === 'admin');
		});
		return () => {
			stale = true;
		};
	});

	async function load() {
		const res = await loadAccounts();
		if (res.ok) accounts = res.data;
		else error = res.message;
	}
	void load();

	async function create(e: SubmitEvent) {
		e.preventDefault();
		formError = '';
		const currency = form.currency.trim().toUpperCase();
		if (!knownCurrency(currency)) {
			formError = t('accounts.error.currency');
			return;
		}
		const opening = parseAmount(form.openingBalance || '0', currency, decimalSeparator());
		if (opening === null) {
			formError = t('accounts.error.openingBalance');
			return;
		}
		const household = canJoint ? households.selected : null;
		busy = true;
		const res = await request(
			api.POST('/accounts', {
				body: {
					name: form.name.trim(),
					type: form.type,
					currency,
					openingBalance: toMoney(opening, currency),
					...(form.color ? { color: form.color } : {}),
					...(form.icon ? { icon: form.icon as AccountIconName } : {}),
					...(form.joint && household ? { householdId: household.id } : {})
				}
			})
		);
		busy = false;
		if (!res.ok) {
			formError = res.message;
			return;
		}
		toast.success(t('accounts.created'));
		form = { ...form, name: '', openingBalance: '0', joint: false, color: '', icon: '' };
		showForm = false;
		await load();
	}

	/** The bank that feeds it has not synced for two days: its balance may be old. */
	const staleSince = (a: Account) =>
		Boolean(a.bankUpdatedAt && Date.now() - Date.parse(a.bankUpdatedAt) > 2 * 86_400_000);
</script>

<svelte:head>
	<title>{pageTitle(t('nav.accounts'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<h1 class="text-3xl font-semibold tracking-tight">{t('nav.accounts')}</h1>
	<div class="flex gap-2">
		<Button variant="outline" href={resolve('/(app)/transactions/transfer')}>
			{t('transfer.title')}
		</Button>
		<Button onclick={() => (showForm = !showForm)} aria-expanded={showForm}>
			{t('accounts.new')}
		</Button>
	</div>
</header>

<div class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-2">
	{#if showForm}
		<Card.Root class="col-span-full rounded-2xl border-none shadow-sm">
			<Card.Header>
				<Card.Title>{t('accounts.new')}</Card.Title>
			</Card.Header>
			<Card.Content>
				<form class="flex flex-col gap-4" onsubmit={create}>
					<FormError message={formError} />
					<div class="grid gap-2">
						<Label for="acc-name">{t('accounts.field.name')}</Label>
						<Input id="acc-name" required maxlength={100} bind:value={form.name} />
					</div>
					<div class="grid gap-4 sm:grid-cols-2">
						<div class="grid gap-2">
							<Label for="acc-type">{t('accounts.field.type')}</Label>
							<select id="acc-type" class={SELECT_CLASS} bind:value={form.type}>
								{#each TYPES as type (type)}
									<option value={type}>{t(`accounts.type.${type}`)}</option>
								{/each}
							</select>
						</div>
						<div class="grid gap-2">
							<Label for="acc-currency">{t('accounts.field.currency')}</Label>
							<Input
								id="acc-currency"
								required
								maxlength={3}
								autocapitalize="characters"
								class="uppercase"
								bind:value={form.currency}
								aria-describedby="acc-currency-hint"
							/>
							<p id="acc-currency-hint" class="text-xs text-muted-foreground">
								{t('accounts.field.currencyHint')}
							</p>
						</div>
					</div>
					<div class="grid gap-2">
						<Label for="acc-opening">{t('accounts.field.openingBalance')}</Label>
						<Input
							id="acc-opening"
							inputmode="decimal"
							autocomplete="off"
							bind:value={form.openingBalance}
						/>
					</div>
					<AccountAppearance bind:color={form.color} bind:icon={form.icon} type={form.type} />
					{#if canJoint && households.selected}
						<label class="flex items-center gap-2 text-sm font-medium">
							<input type="checkbox" bind:checked={form.joint} />
							{t('accounts.field.joint', { household: households.selected.name })}
						</label>
					{/if}
					<Button type="submit" disabled={busy}>{t('accounts.create')}</Button>
				</form>
			</Card.Content>
		</Card.Root>
	{/if}

	<FormError message={error} />

	{#if accounts === null}
		{#if !error}<p class="text-sm text-muted-foreground">{t('common.loading')}</p>{/if}
	{:else if visible.length === 0}
		<p class="text-sm text-muted-foreground">{t('page.accounts.empty')}</p>
	{:else}
		{#each groups as g (g.key)}
			<section class="flex flex-col gap-2" aria-labelledby={`grp-${g.key}`}>
				<div class="flex flex-wrap items-baseline justify-between gap-x-4 px-1">
					<h2 id={`grp-${g.key}`} class="text-lg font-semibold">{t(`accounts.group.${g.key}`)}</h2>
					<p class="text-sm text-muted-foreground tabular-nums">
						{g.totals
							.map((x) => t('accounts.groupTotal', { amount: formatMoney(x.minor, x.currency) }))
							.join(' · ')}
					</p>
				</div>
				<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
					{#each g.accounts as a (a.id)}
						<a
							href={resolve('/(app)/accounts/[accountId]', { accountId: a.id })}
							class="flex items-center gap-3 px-5 py-4 transition-colors hover:bg-muted/60"
						>
							<AccountBadge account={a} iconOnly size="md" />
							<div class="flex min-w-0 flex-1 flex-col gap-1">
								<span class="truncate font-medium">{a.name}</span>
								{#if staleSince(a)}
									<span class="text-xs text-destructive">
										{t('accounts.stale', { date: formatDate(a.bankUpdatedAt!) })}
									</span>
								{/if}
								<span class="flex flex-wrap gap-1">
									<Badge variant="secondary">{t(`accounts.type.${a.type}`)}</Badge>
									<Badge variant="outline">
										{a.householdId ? t('accounts.joint') : t('accounts.personal')}
									</Badge>
									{#if a.archived}<Badge variant="outline">{t('accounts.archived')}</Badge>{/if}
									{#if a.driftPersistent}
										<Badge variant="destructive">{t('accounts.drift.badge')}</Badge>
									{/if}
								</span>
							</div>
							<span
								class="text-lg font-semibold tabular-nums {minorOf(a.balance) < 0n
									? 'text-destructive'
									: ''}"
							>
								{formatMoney(minorOf(a.balance), a.currency)}
								{#if a.balanceIncomplete}
									<span class="block text-right text-xs font-normal text-muted-foreground">
										{t('invest.incomplete')}
									</span>
								{/if}
							</span>
							<ChevronRightIcon class="size-4 shrink-0 text-muted-foreground" />
						</a>
					{/each}
				</Card.Root>
			</section>
		{/each}
	{/if}
</div>
