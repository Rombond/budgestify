<script lang="ts">
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatDate, formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t, type Key } from '#lib/i18n/index.svelte.js';
	import {
		loadMembers,
		SELECT_CLASS,
		today,
		type Member,
		type Transaction
	} from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import {
		amountPlaceholder,
		type Money,
		knownCurrency,
		minorOf,
		parseAmount,
		toMoney
	} from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';
	import { loadGuests, partyMap, type Guest } from '#lib/sharing/data.js';
	import {
		dateWindow,
		matchCandidates,
		settlementActions,
		suggestionAction,
		type Actor,
		type Balances,
		type Settlement
	} from '#lib/sharing/settlements.js';

	const decimal = decimalSeparator();

	let members = $state<Member[]>([]);
	let guests = $state<Guest[]>([]);
	let balances = $state<Balances | null>(null);
	let settlements = $state<Settlement[]>([]);
	let loaded = $state(false);
	let loadError = $state('');
	let error = $state('');
	let busy = $state(false);
	let form = $state({ from: session.user?.id ?? '', to: '', amount: '', currency: '', date: '' });
	let formError = $state('');
	/** A forgiveness waiting for the creditor's confirmation: "from>to>minor". */
	let forgiving = $state('');
	/** The Settlement whose proving Transaction is being picked, and the candidates. */
	let matching = $state<{ id: string; candidates: Transaction[] } | null>(null);

	const household = $derived(households.selected);
	const me = $derived(session.user?.id ?? '');
	const isAdmin = $derived(members.some((m) => m.userId === me && m.role === 'admin'));
	const parties = $derived(partyMap(members, guests, balances?.members ?? []));
	const actor = $derived<Actor>({ me, isAdmin, parties });
	const nameOf = (id: string) =>
		id === me ? t('balances.you') : (parties.get(id)?.name ?? t('split.former'));
	const refCurrency = $derived(balances?.referenceCurrency ?? household?.referenceCurrency ?? '');
	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	// anyone can be picked on either side: the server decides, and submitForm refuses what the User cannot do
	const options = $derived([...parties.values()]);
	const fromOptions = $derived(options);
	const toOptions = $derived(options.filter((p) => p.id !== form.from));
	const forgivingNow = $derived(form.to === me && form.from !== me && form.from !== '');
	const linkedIds = $derived(
		new Set(
			settlements.flatMap((s) =>
				[s.transactionId, s.paidTransactionId].filter((x) => x !== undefined)
			)
		)
	);

	async function load(id: string, isStale: () => boolean) {
		const path = { params: { path: { householdId: id } } };
		const [mem, gst, bal, list] = await Promise.all([
			loadMembers(id),
			loadGuests(id),
			request(api.GET('/households/{householdId}/balances', path)),
			request(api.GET('/households/{householdId}/settlements', path))
		]);
		if (isStale()) return;
		const failed = [mem, bal, list].find((r) => !r.ok);
		loadError = failed && !failed.ok ? failed.message : '';
		if (mem.ok) members = mem.data;
		guests = gst.ok ? gst.data : [];
		if (bal.ok) balances = bal.data;
		if (list.ok) settlements = list.data;
		loaded = true;
	}

	// bumped by every load, so an older answer never overwrites a newer one
	let generation = 0;

	$effect(() => {
		if (!households.loaded) return;
		const id = household?.id;
		members = [];
		guests = [];
		balances = null;
		settlements = [];
		loaded = false;
		loadError = '';
		forgiving = '';
		matching = null;
		form = { from: me, to: '', amount: '', currency: household?.referenceCurrency ?? '', date: '' };
		if (!id) return;
		const g = ++generation;
		void load(id, () => g !== generation);
		return () => {
			generation++;
		};
	});

	function reload() {
		if (!household) return Promise.resolve();
		const g = ++generation;
		return load(household.id, () => g !== generation);
	}

	/** Records a Settlement; the toast says what happened. */
	async function record(from: string, to: string, minor: bigint, currency: string, date?: string) {
		if (!household) return false;
		busy = true;
		error = '';
		const res = await request(
			api.POST('/households/{householdId}/settlements', {
				params: { path: { householdId: household.id } },
				body: {
					fromMemberId: from,
					toMemberId: to,
					amount: toMoney(minor, currency),
					date: date || undefined
				}
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return false;
		}
		toast.success(
			res.data.status === 'confirmed' ? t('settlements.forgiven') : t('settlements.recorded')
		);
		await reload();
		return true;
	}

	async function submitForm(e: SubmitEvent) {
		e.preventDefault();
		formError = '';
		const currency = form.currency.trim().toUpperCase();
		if (!knownCurrency(currency)) {
			formError = t('accounts.error.currency');
			return;
		}
		const minor = parseAmount(form.amount, currency, decimal);
		if (minor === null || minor <= 0n) {
			formError = t('settlements.error.amount');
			return;
		}
		if (!form.from || !form.to) {
			formError = t('settlements.error.members');
			return;
		}
		if (!suggestionAction(form.from, form.to, actor)) {
			formError = t('settlements.error.notAllowed');
			return;
		}
		if (await record(form.from, form.to, minor, currency, form.date)) {
			form.amount = '';
			form.date = '';
		}
	}

	async function act(s: Settlement, action: 'confirm' | 'cancel') {
		busy = true;
		error = '';
		const path = { params: { path: { settlementId: s.id } } };
		const res = await request(
			action === 'confirm'
				? api.POST('/settlements/{settlementId}/confirm', path)
				: api.POST('/settlements/{settlementId}/cancel', path)
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			// a 409 means it changed meanwhile
			if (res.status === 409) await reload();
			return;
		}
		toast.success(
			action === 'confirm'
				? t('settlements.confirmed')
				: t(s.status === 'confirmed' ? 'settlements.reopened' : 'settlements.cancelled')
		);
		await reload();
	}

	async function pickMatch(s: Settlement) {
		busy = true;
		error = '';
		const w = dateWindow(s.date, 5);
		const found: Transaction[] = [];
		let cursor: string | undefined;
		// the window is a few days wide: a handful of pages at most
		for (let page = 0; page < 10; page++) {
			const res = await request(
				api.GET('/transactions', {
					params: { query: { from: w.from, to: w.to, limit: 200, cursor } }
				})
			);
			if (!res.ok) {
				busy = false;
				error = res.message;
				return;
			}
			found.push(...res.data.transactions);
			cursor = res.data.nextCursor;
			if (!cursor) break;
		}
		busy = false;
		matching = { id: s.id, candidates: matchCandidates(s, found, me, linkedIds) };
	}

	async function match(s: Settlement, transactionId: string) {
		busy = true;
		error = '';
		const res = await request(
			api.PUT('/settlements/{settlementId}/match', {
				params: { path: { settlementId: s.id } },
				body: { transactionId }
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t(s.fromMemberId === me ? 'settlements.linked' : 'settlements.confirmed'));
		matching = null;
		await reload();
	}

	/** Takes the Settlement's own linked line back: it counts again as income or spending. */
	async function unlink(s: Settlement) {
		busy = true;
		error = '';
		const res = await request(
			api.DELETE('/settlements/{settlementId}/transaction', {
				params: { path: { settlementId: s.id } }
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			// a 409 means it changed meanwhile
			if (res.status === 409) await reload();
			return;
		}
		toast.success(t('settlements.unlinked'));
		await reload();
	}

	/** The line a balance issue is about: a Transaction links to it, a Settlement is shown by its parties. */
	function issueSettlement(id: string | undefined): Settlement | undefined {
		return settlements.find((s) => s.id === id);
	}
</script>

<svelte:head>
	<title>{pageTitle(t('balances.title'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('balances.title')}</h1>

{#snippet who(from: string, to: string)}
	{t('settlements.fromTo', { from: nameOf(from), to: nameOf(to) })}
{/snippet}

{#if !households.loaded}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{:else if !household}
	<p class="text-sm text-muted-foreground">
		{t('sharing.noHousehold')}
		<a
			class="text-primary underline-offset-4 hover:underline"
			href={resolve('/(app)/more/households')}
		>
			{t('households.title')}
		</a>
	</p>
{:else}
	<p class="mb-6 text-sm text-muted-foreground">
		{household.name} ·
		<a
			class="text-primary underline-offset-4 hover:underline"
			href={resolve('/(app)/more/sharing')}
		>
			{t('sharing.title')}
		</a>
	</p>
	<FormError message={loadError} />
	{#if !loaded}
		<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
	{:else if balances}
		<div
			class="grid grid-cols-[minmax(0,1fr)] items-start gap-8 xl:grid-cols-2 xl:[&>:last-child]:col-span-full xl:[&>[role=alert]]:col-span-full"
		>
			{#if !balances.complete}
				<Alert.Root>
					<Alert.Title>{t('balances.incomplete.title')}</Alert.Title>
					<Alert.Description>
						<p>{t('balances.incomplete.description')}</p>
						{#each [{ key: 'unconverted', issues: balances.unconverted }, { key: 'unresolved', issues: balances.unresolved }] as group (group.key)}
							{#if group.issues.length > 0}
								<h3 class="mt-3 font-medium">
									{t(`balances.${group.key}.title` as Key)}
								</h3>
								<ul class="mt-1 list-disc pl-5">
									{#each group.issues as issue, i (`${issue.transactionId ?? issue.settlementId}:${i}`)}
										{@const settlement = issueSettlement(issue.settlementId)}
										<li>
											{#if issue.transactionId}
												<a
													class="text-primary underline-offset-4 hover:underline"
													href={resolve('/(app)/transactions/[transactionId]', {
														transactionId: issue.transactionId
													})}
												>
													{t('balances.issue.line')}
												</a>
											{:else if settlement}
												{t('balances.issue.settlement', {
													parties: t('settlements.fromTo', {
														from: nameOf(settlement.fromMemberId),
														to: nameOf(settlement.toMemberId)
													})
												})}
											{:else}
												{t('balances.issue.settlementOther')}
											{/if}
											{#if issue.amount}· {money(issue.amount)}{/if}
											· {t(`balances.reason.${issue.reason}` as Key)}
										</li>
									{/each}
								</ul>
							{/if}
						{/each}
					</Alert.Description>
				</Alert.Root>
			{/if}

			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">{t('balances.members')}</h2>
				<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
					{#each balances.members as m (m.memberId)}
						{@const minor = minorOf(m.net)}
						<div class="flex flex-wrap items-center gap-2 px-5 py-3">
							<span class="font-medium">{m.memberId === me ? t('balances.you') : m.name}</span>
							{#if m.guest}<Badge variant="outline">{t('split.guest')}</Badge>{/if}
							{#if m.former}<Badge variant="outline">{t('balances.former')}</Badge>{/if}
							{#if m.overpaid}<Badge variant="secondary">{t('balances.overpaid')}</Badge>{/if}
							<span class="flex-1"></span>
							<span
								class="tabular-nums {minor > 0n
									? 'text-emerald-600 dark:text-emerald-400'
									: minor < 0n
										? 'text-destructive'
										: 'text-muted-foreground'}"
							>
								{formatMoney(minor, m.net.currency)}
							</span>
							<span class="w-full text-xs text-muted-foreground sm:w-auto">
								{minor > 0n
									? t('balances.isOwed')
									: minor < 0n
										? t('balances.owes')
										: t('balances.settled')}
							</span>
						</div>
					{/each}
				</Card.Root>
				<p class="px-1 text-xs text-muted-foreground">
					{t('balances.referenceNote', { currency: balances.referenceCurrency })}
				</p>
			</section>

			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">{t('balances.suggestions')}</h2>
				<FormError message={error} />
				{#if balances.suggestions.length === 0}
					<p class="px-1 text-sm text-muted-foreground">{t('balances.noSuggestions')}</p>
				{:else}
					<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
						{#each balances.suggestions as s (`${s.fromMemberId}>${s.toMemberId}`)}
							{@const action = suggestionAction(s.fromMemberId, s.toMemberId, actor)}
							{@const key = `${s.fromMemberId}>${s.toMemberId}>${s.amount.minor}`}
							<div class="flex flex-wrap items-center gap-3 px-5 py-3">
								<span class="min-w-0 flex-1">{@render who(s.fromMemberId, s.toMemberId)}</span>
								<span class="font-medium tabular-nums">{money(s.amount)}</span>
								{#if action === 'pay'}
									<Button
										size="sm"
										disabled={busy}
										onclick={() =>
											record(s.fromMemberId, s.toMemberId, minorOf(s.amount), s.amount.currency)}
									>
										{t('settlements.markPaid')}
									</Button>
								{:else if action === 'forgive'}
									{#if forgiving === key}
										<span class="text-sm">{t('settlements.confirmForgive')}</span>
										<Button
											size="sm"
											variant="destructive"
											disabled={busy}
											onclick={async () => {
												await record(
													s.fromMemberId,
													s.toMemberId,
													minorOf(s.amount),
													s.amount.currency
												);
												forgiving = '';
											}}
										>
											{t('settlements.forgive')}
										</Button>
										<Button size="sm" variant="ghost" onclick={() => (forgiving = '')}>
											{t('common.cancel')}
										</Button>
									{:else}
										<Button size="sm" variant="outline" onclick={() => (forgiving = key)}>
											{t('settlements.forgive')}
										</Button>
									{/if}
								{/if}
							</div>
						{/each}
					</Card.Root>
				{/if}
			</section>

			<section class="space-y-2">
				<h2 class="px-1 text-lg font-semibold">{t('settlements.title')}</h2>
				{#if settlements.length === 0}
					<p class="px-1 text-sm text-muted-foreground">{t('settlements.empty')}</p>
				{:else}
					<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
						{#each settlements as s (s.id)}
							{@const can = settlementActions(s, actor)}
							{@const own = s.fromMemberId === me ? s.paidTransactionId : s.transactionId}
							<div class="flex flex-col gap-2 px-5 py-3">
								<div class="flex flex-wrap items-center gap-2">
									<span class="min-w-0 flex-1">{@render who(s.fromMemberId, s.toMemberId)}</span>
									<span class="font-medium tabular-nums">{money(s.amount)}</span>
									<Badge
										variant={s.status === 'cancelled'
											? 'outline'
											: s.status === 'confirmed'
												? 'default'
												: 'secondary'}
									>
										{t(`settlements.status.${s.status}` as Key)}
									</Badge>
								</div>
								<div class="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
									<span>{formatDate(`${s.date}T00:00:00`)}</span>
									{#if own}
										<a
											class="text-primary underline-offset-4 hover:underline"
											href={resolve('/(app)/transactions/[transactionId]', {
												transactionId: own
											})}
										>
											{t('settlements.provedBy')}
										</a>
									{/if}
									<span class="flex-1"></span>
									{#if can.confirm}
										<Button size="sm" disabled={busy} onclick={() => act(s, 'confirm')}>
											{t('settlements.confirm')}
										</Button>
									{/if}
									{#if can.match}
										<Button
											size="sm"
											variant="outline"
											disabled={busy}
											onclick={() => pickMatch(s)}
										>
											{t('settlements.match')}
										</Button>
									{/if}
									{#if can.unlink}
										<Button size="sm" variant="outline" disabled={busy} onclick={() => unlink(s)}>
											{t('settlements.unlink')}
										</Button>
									{/if}
									{#if can.cancel}
										<Button
											size="sm"
											variant="ghost"
											disabled={busy}
											onclick={() => act(s, 'cancel')}
										>
											{t('settlements.cancel')}
										</Button>
									{/if}
									{#if can.reopen}
										<Button
											size="sm"
											variant="ghost"
											disabled={busy}
											onclick={() => act(s, 'cancel')}
										>
											{t('settlements.reopen')}
										</Button>
									{/if}
								</div>
								{#if matching?.id === s.id}
									<div class="rounded-lg border p-3 text-sm">
										{#if matching.candidates.length === 0}
											<p class="text-muted-foreground">{t('settlements.match.none')}</p>
										{:else}
											<p class="mb-2">{t('settlements.match.pick')}</p>
											<ul class="flex flex-col gap-1">
												{#each matching.candidates as c (c.id)}
													<li class="flex flex-wrap items-center gap-2">
														<span class="min-w-0 flex-1 truncate">
															{formatDate(`${c.date}T00:00:00`)} · {c.description || t('tx.title')}
														</span>
														<Button size="sm" disabled={busy} onclick={() => match(s, c.id)}>
															{t('settlements.match.use')}
														</Button>
													</li>
												{/each}
											</ul>
										{/if}
										<Button
											size="sm"
											variant="ghost"
											class="mt-2"
											onclick={() => (matching = null)}
										>
											{t('common.cancel')}
										</Button>
									</div>
								{/if}
							</div>
						{/each}
					</Card.Root>
				{/if}

				<Card.Root class="mt-4 rounded-2xl border-none shadow-sm">
					<Card.Header>
						<Card.Title>{t('settlements.new.title')}</Card.Title>
						<Card.Description>{t('settlements.new.description')}</Card.Description>
					</Card.Header>
					<Card.Content>
						<form class="flex flex-col gap-4" onsubmit={submitForm}>
							<FormError message={formError} />
							<div class="grid gap-4 sm:grid-cols-2">
								<div class="grid gap-2">
									<Label for="st-from">{t('settlements.field.from')}</Label>
									<select id="st-from" class={SELECT_CLASS} bind:value={form.from}>
										<option value="" disabled>{t('settlements.field.pick')}</option>
										{#each fromOptions as p (p.id)}
											<option value={p.id}>{nameOf(p.id)}</option>
										{/each}
									</select>
								</div>
								<div class="grid gap-2">
									<Label for="st-to">{t('settlements.field.to')}</Label>
									<select id="st-to" class={SELECT_CLASS} bind:value={form.to}>
										<option value="" disabled>{t('settlements.field.pick')}</option>
										{#each toOptions as p (p.id)}
											<option value={p.id}>{nameOf(p.id)}</option>
										{/each}
									</select>
								</div>
								<div class="grid gap-2">
									<Label for="st-amount">{t('settlements.field.amount')}</Label>
									<Input
										id="st-amount"
										required
										inputmode="decimal"
										placeholder={amountPlaceholder(
											form.currency || refCurrency,
											decimalSeparator()
										)}
										bind:value={form.amount}
									/>
								</div>
								<div class="grid grid-cols-2 gap-4">
									<div class="grid gap-2">
										<Label for="st-currency">{t('settlements.field.currency')}</Label>
										<Input
											id="st-currency"
											required
											maxlength={3}
											class="uppercase"
											bind:value={form.currency}
										/>
									</div>
									<div class="grid gap-2">
										<Label for="st-date">{t('settlements.field.date')}</Label>
										<Input id="st-date" type="date" max={today()} bind:value={form.date} />
									</div>
								</div>
							</div>
							{#if forgivingNow}
								<p class="text-sm text-muted-foreground">{t('settlements.forgiveHint')}</p>
							{/if}
							<Button type="submit" disabled={busy}>
								{forgivingNow ? t('settlements.forgive') : t('settlements.markPaid')}
							</Button>
						</form>
					</Card.Content>
				</Card.Root>
			</section>
		</div>
	{/if}
{/if}
