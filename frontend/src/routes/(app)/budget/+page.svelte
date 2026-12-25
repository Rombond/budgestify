<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { api } from '#lib/api/client.js';
	import CapTree from '#lib/components/app/cap-tree.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import LtlCurrencies from '#lib/components/app/ltl-currencies.svelte';
	import LeftToLiveCard from '#lib/components/app/left-to-live-card.svelte';
	import MonthPicker from '#lib/components/app/month-picker.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import {
		buildCapTree,
		categoryNames,
		flattenCapTree,
		mostCommonCurrency,
		type CapReport,
		type Category
	} from '#lib/budget/caps.js';
	import { monthFromParams } from '#lib/budget/month.js';
	import type { components } from '#lib/api/schema.js';
	import type { ForecastTotals } from '#lib/budget/scenario.js';
	import { loadAccounts, loadMembers, SELECT_CLASS } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { knownCurrency, minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	const month = $derived(monthFromParams(page.url.searchParams));
	const householdId = $derived(households.selected?.id);

	let totals = $state<ForecastTotals[] | null>(null);
	let report = $state<CapReport | null>(null);
	let tree = $state<Category[]>([]);
	// each load fails on its own: the Left to live, the Caps report, the category tree, the Members
	let ltlError = $state('');
	let capsError = $state('');
	let treeError = $state('');
	let membersError = $state('');
	let canEdit = $state(false);
	let memberNames = $state(new Map<string, string>());
	let accountCurrency = $state<string | null>(null);
	let picked = $state('');

	const nodes = $derived(report ? flattenCapTree(buildCapTree(tree, report)) : []);
	const names = $derived(new Map([...memberNames, ...categoryNames(tree)]));
	// a personal tree's currency is free until it has more than one Cap (every personal Cap in one currency)
	const pickable = $derived(!householdId && !!report && report.caps.length <= 1);
	const currency = $derived(
		(pickable && picked) ||
			report?.currency ||
			households.selected?.referenceCurrency ||
			accountCurrency ||
			'EUR'
	);

	function pickMonth(m: string) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved path plus a query
		void goto(`${resolve('/(app)/budget')}?month=${m}`, {
			replace: true
		});
	}

	// a newer load (another month or Household) wins over a slower older one
	let generation = 0;
	async function load(hh: string | undefined, m: string) {
		const g = ++generation;
		const query = { month: m, ...(hh ? { householdId: hh } : {}) };
		const [ltl, caps, cats] = await Promise.all([
			request(api.GET('/budget/left-to-live', { params: { query } })),
			request(api.GET('/budget/caps', { params: { query } })),
			request(api.GET('/categories', { params: { query: hh ? { householdId: hh } : {} } }))
		]);
		if (g !== generation) return;
		ltlError = ltl.ok ? '' : ltl.message;
		capsError = caps.ok ? '' : caps.message;
		treeError = cats.ok ? '' : cats.message;
		// the User's part of the Shared costs is in it, as on the home page
		totals = ltl.ok ? (ltl.data.together ?? ltl.data.totals) : [];
		unresolved = ltl.ok ? (ltl.data.parts ?? []).reduce((n, p) => n + p.unresolved, 0) : 0;
		leftToLive = ltl.ok ? ltl.data : null;
		withParts = ltl.ok && (ltl.data.parts ?? []).length > 0;
		report = caps.ok ? caps.data : null;
		tree = cats.ok ? cats.data : [];
	}

	$effect(() => {
		if (!households.loaded) return;
		const hh = householdId;
		const m = month;
		totals = leftToLive = null;
		report = null;
		ltlError = capsError = treeError = '';
		void load(hh, m);
	});

	// the default currency of a personal tree with no Cap: the one most of the User's Accounts use
	$effect(() => {
		let gone = false;
		void loadAccounts().then((res) => {
			if (!gone && res.ok)
				accountCurrency = mostCommonCurrency(res.data.filter((a) => !a.householdId));
		});
		return () => {
			gone = true;
		};
	});

	// Household admins set a Household's Caps; a personal tree is its owner's
	$effect(() => {
		if (!households.loaded) return;
		const hh = householdId;
		const me = session.user?.id;
		canEdit = !hh;
		membersError = '';
		memberNames = new Map(me && session.user ? [[me, session.user.displayName]] : []);
		if (!hh || !me) return;
		let gone = false;
		void loadMembers(hh).then((res) => {
			if (gone) return;
			if (!res.ok) {
				membersError = res.message;
				return;
			}
			canEdit = res.data.some((m) => m.userId === me && m.role === 'admin');
			memberNames = new Map(res.data.map((m) => [m.userId, m.displayName]));
		});
		return () => {
			gone = true;
		};
	});

	let leftToLive = $state<components['schemas']['LeftToLive'] | null>(null);
	let withParts = $state(false);
	let unresolved = $state(0);
	const reload = () => load(householdId, month);
</script>

<svelte:head>
	<title>{pageTitle(t('budget.title'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<h1 class="text-3xl font-semibold tracking-tight">{t('budget.title')}</h1>
	<div class="flex flex-wrap items-center gap-2">
		<MonthPicker {month} onchange={pickMonth} />
		<Button variant="outline" href={`${resolve('/(app)/budget/scenarios')}?month=${month}`}>
			{t('budget.scenarios.title')}
		</Button>
	</div>
</header>

<div
	class="grid grid-cols-[minmax(0,1fr)] items-start gap-8 xl:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] 2xl:grid-cols-[minmax(0,1fr)_minmax(0,3fr)]"
>
	<section class="flex flex-col gap-3" aria-labelledby="ltl-heading">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<h2 id="ltl-heading" class="text-lg font-semibold">{t('budget.ltl.heading')}</h2>
		</div>
		<p class="text-sm text-muted-foreground">
			{t('budget.ltl.hint')}
			{#if withParts}{t('budget.ltl.parts')}{/if}
			{#if unresolved > 0}{t('home.ltl.unresolved', { count: unresolved })}{/if}
		</p>
		<FormError message={ltlError} />
		{#if totals === null}
			{#if !ltlError}<p class="text-sm text-muted-foreground">{t('common.loading')}</p>{/if}
		{:else if totals.length === 0}
			<p class="text-sm text-muted-foreground">{t('budget.ltl.empty')}</p>
		{:else}
			<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-1">
				{#each totals as tot (tot.currency)}
					<LeftToLiveCard totals={tot} />
				{/each}
			</div>
		{/if}
		{#if leftToLive}
			<LtlCurrencies data={leftToLive} class="text-sm text-muted-foreground" />
		{/if}
	</section>

	<section class="flex flex-col gap-3" aria-labelledby="caps-heading">
		<h2 id="caps-heading" class="text-lg font-semibold">{t('budget.caps.heading')}</h2>
		<FormError message={capsError} />
		{#if treeError}
			<FormError message={t('budget.caps.treeError', { message: treeError })} />
		{/if}
		{#if membersError}
			<FormError message={t('budget.caps.membersError', { message: membersError })} />
		{/if}
		{#if report}
			{#if pickable && canEdit}
				<label class="flex flex-wrap items-center gap-2 text-sm">
					<span>{t('budget.caps.currency')}</span>
					<input
						class={[SELECT_CLASS, 'w-24 uppercase']}
						maxlength={3}
						autocapitalize="characters"
						value={currency}
						onchange={(e) => {
							const v = e.currentTarget.value.trim().toUpperCase();
							picked = knownCurrency(v) ? v : '';
							e.currentTarget.value = currency;
						}}
					/>
					<span class="text-muted-foreground">{t('budget.caps.currencyHint')}</span>
				</label>
			{/if}
			{#if report.alerts.length > 0}
				<Alert.Root>
					<TriangleAlertIcon />
					<Alert.Title>{t('budget.caps.alerts.title')}</Alert.Title>
					<Alert.Description>
						<ul class="list-disc pl-4">
							{#each report.alerts as a (a.categoryId)}
								<li>
									{t('budget.caps.alerts.item', {
										name: names.get(a.categoryId) ?? t('history.unknown'),
										cap: formatMoney(minorOf(a.cap), a.cap.currency),
										children: formatMoney(minorOf(a.childrenCaps), a.childrenCaps.currency),
										list: a.childrenIds
											.map((id) => names.get(id) ?? t('history.unknown'))
											.join(', ')
									})}
								</li>
							{/each}
						</ul>
					</Alert.Description>
				</Alert.Root>
			{/if}
			{#if report.currency && report.unconverted.length > 0}
				<Alert.Root>
					<Alert.Title>{t('budget.caps.unconverted.title', { currency })}</Alert.Title>
					<Alert.Description>
						<ul class="list-disc pl-4">
							{#each report.unconverted as u, i (i)}
								<li>
									{t('budget.caps.unconverted.item', {
										name: u.categoryId
											? (names.get(u.categoryId) ?? t('history.unknown'))
											: t('budget.caps.uncategorised'),
										amount: formatMoney(minorOf(u.amount), u.amount.currency)
									})}
								</li>
							{/each}
						</ul>
					</Alert.Description>
				</Alert.Root>
			{/if}
			{#if !canEdit && householdId}
				<p class="text-sm text-muted-foreground">{t('budget.caps.adminsOnly')}</p>
			{/if}
			{#if nodes.length === 0}
				<p class="text-sm text-muted-foreground">{t('budget.caps.empty')}</p>
			{:else}
				<Card.Root class="px-5 py-2">
					<CapTree {nodes} {currency} {canEdit} {names} onchange={reload} />
				</Card.Root>
			{/if}
		{:else if !capsError}
			<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
		{/if}
	</section>
</div>
