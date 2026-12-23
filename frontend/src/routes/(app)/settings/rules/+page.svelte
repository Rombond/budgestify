<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import RuleForm from '#lib/components/app/rule-form.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { optionPath, type CategoryOption } from '#lib/ledger/categories.js';
	import { loadAccounts, loadCategories, SELECT_CLASS, type Account } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import {
		accountFitsRule,
		moveRule,
		prefillOf,
		type Rule,
		type SuggestedRule
	} from '#lib/ledger/rules.js';
	import { session } from '#lib/session.svelte.js';
	import ArrowDownIcon from '@lucide/svelte/icons/arrow-down';
	import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';

	type Charge = components['schemas']['RecurringCharge'];
	type AutoApply = components['schemas']['CategorisationSettings']['autoApply'];
	const AUTO_APPLY: AutoApply[] = ['all', 'high', 'off'];

	let rules = $state<Rule[]>([]);
	let accounts = $state<Account[]>([]);
	let categories = $state<CategoryOption[]>([]);
	let charges = $state<Charge[]>([]);
	let suggested = $state<SuggestedRule[]>([]);
	let autoApply = $state<AutoApply>('all');
	let loaded = $state(false);
	let error = $state('');
	let actionError = $state('');
	let busy = $state(false);
	// a link from a transaction opens the form once, prefilled
	const initialPrefill = page.url.searchParams.has('contains')
		? prefillOf(page.url.searchParams)
		: undefined;
	// A link from a line names the rule's owner (its Household, "" for personal). It decides whose rules this page
	// shows without touching the Household picked in the header; otherwise that pick decides.
	const pinned = initialPrefill ? initialPrefill.householdId : null;
	const ownerId = $derived(
		pinned !== null && (pinned === '' || households.list.some((h) => h.id === pinned))
			? pinned
			: (households.selected?.id ?? '')
	);
	// the pick may be an archived Household, which `list` leaves out
	const household = $derived(
		households.selected?.id === ownerId
			? households.selected
			: (households.list.find((h) => h.id === ownerId) ?? null)
	);
	let prefill = $state(initialPrefill);
	/** 'new', the rule being edited, or null when no form is open. */
	let editing = $state<'new' | Rule | null>(initialPrefill ? 'new' : null);
	let confirming = $state<string | null>(null);

	async function load(householdId: string | undefined, isStale: () => boolean) {
		const [list, accs, cats, chs, sugg, settings] = await Promise.all([
			request(
				api.GET('/categorisation-rules', { params: { query: householdId ? { householdId } : {} } })
			),
			loadAccounts(),
			loadCategories(householdId),
			request(
				api.GET('/recurring-charges', { params: { query: householdId ? { householdId } : {} } })
			),
			request(
				api.GET('/categorisation-rules/suggestions', {
					params: { query: householdId ? { householdId } : {} }
				})
			),
			request(
				api.GET('/categorisation/settings', {
					params: { query: householdId ? { householdId } : {} }
				})
			)
		]);
		if (isStale()) return;
		if (!list.ok) {
			error = list.message;
			return;
		}
		// without a Household the API also lists the Households' rules
		rules = householdId ? list.data : list.data.filter((r) => !r.householdId);
		accounts = accs.ok ? accs.data.filter((a) => !a.archived) : [];
		categories = cats.ok ? cats.data : [];
		const me = session.user?.id;
		charges = chs.ok
			? chs.data.filter(
					(c) => !c.archived && (householdId ? c.householdId === householdId : c.ownerUserId === me)
				)
			: [];
		// without a Household the API also suggests the Households' rules: this page shows one owner's
		suggested = sugg.ok
			? sugg.data.filter((s) => (s.householdId ?? '') === (householdId ?? ''))
			: [];
		autoApply = settings.ok ? settings.data.autoApply : 'all';
		loaded = true;
	}

	$effect(() => {
		if (!households.loaded) return; // the owner is known once the Households are
		const id = ownerId || undefined;
		let stale = false;
		loaded = false;
		error = '';
		editing = untrack(() => prefill) ? 'new' : null;
		void load(id, () => stale);
		return () => {
			stale = true;
		};
	});

	const categoryName = $derived(new Map(categories.map((c) => [c.id, optionPath(c)])));
	/** The Accounts a rule of this owner may name. */
	const ruleAccounts = $derived(
		accounts.filter((a) => accountFitsRule(a, ownerId, session.user?.id ?? ''))
	);
	const accountName = $derived(new Map(accounts.map((a) => [a.id, a.name])));

	/** A Merchant key written for people (the key is upper-case: "HYDRO QUEBEC" -> "Hydro Quebec"). */
	const merchantLabel = (key: string) =>
		key.toLowerCase().replace(/(^|\s)\S/g, (c) => c.toUpperCase());

	/** "contains “x” · money out · up to 50,00 € → Food" */
	function summary(r: Rule): string {
		const parts: string[] = [];
		if (r.contains) parts.push(t('rules.summary.contains', { text: r.contains }));
		if (r.startsWith) parts.push(t('rules.summary.startsWith', { text: r.startsWith }));
		if (r.merchantKey)
			parts.push(t('rules.summary.merchant', { merchant: merchantLabel(r.merchantKey) }));
		if (r.accountId)
			parts.push(t('rules.summary.account', { account: accountName.get(r.accountId) ?? '…' }));
		if (r.sign !== 'any') parts.push(t(`rules.summary.${r.sign}`));
		if (r.amountMin)
			parts.push(
				t('rules.summary.min', { amount: formatMoney(minorOf(r.amountMin), r.amountMin.currency) })
			);
		if (r.amountMax)
			parts.push(
				t('rules.summary.max', { amount: formatMoney(minorOf(r.amountMax), r.amountMax.currency) })
			);
		parts.push(t('rules.summary.then', { category: categoryName.get(r.categoryId) ?? '…' }));
		return parts.join(' · ');
	}

	function saved(r: Rule) {
		const isNew = editing === 'new';
		toast.success(t(isNew ? 'rules.created' : 'rules.saved'));
		rules = isNew ? [...rules, r] : rules.map((x) => (x.id === r.id ? r : x));
		editing = null;
		prefill = undefined;
	}

	async function move(index: number, by: -1 | 1) {
		const ids = moveRule(
			rules.map((r) => r.id),
			index,
			by
		);
		if (ids.every((id, i) => id === rules[i].id)) return;
		busy = true;
		actionError = '';
		const res = await request(
			api.PUT('/categorisation-rules/order', { body: { householdId: household?.id, ruleIds: ids } })
		);
		busy = false;
		if (res.ok) rules = res.data;
		else actionError = res.message;
	}

	async function remove(id: string) {
		busy = true;
		actionError = '';
		const res = await request(
			api.DELETE('/categorisation-rules/{ruleId}', { params: { path: { ruleId: id } } })
		);
		busy = false;
		confirming = null;
		if (!res.ok) {
			actionError = res.message;
			return;
		}
		toast.success(t('rules.deleted'));
		rules = rules.filter((r) => r.id !== id);
	}

	async function setAutoApply(mode: AutoApply): Promise<boolean> {
		busy = true;
		actionError = '';
		const res = await request(
			api.PUT('/categorisation/settings', {
				params: { query: ownerId ? { householdId: ownerId } : {} },
				body: { autoApply: mode }
			})
		);
		busy = false;
		if (res.ok) {
			autoApply = res.data.autoApply;
			toast.success(t('rules.auto.saved'));
		} else actionError = res.message;
		return res.ok;
	}

	async function createSuggested(s: SuggestedRule) {
		busy = true;
		actionError = '';
		const res = await request(
			api.POST('/categorisation-rules', {
				body: {
					name: s.merchant,
					merchantKey: s.merchantKey,
					sign: s.sign,
					categoryId: s.categoryId,
					...(s.householdId ? { householdId: s.householdId } : {})
				}
			})
		);
		busy = false;
		if (!res.ok) {
			actionError = res.message;
			return;
		}
		toast.success(t('rules.created'));
		rules = [...rules, res.data];
		suggested = suggested.filter((x) => x !== s);
	}

	async function apply() {
		busy = true;
		actionError = '';
		const res = await request(api.POST('/categorisation-rules/apply'));
		busy = false;
		if (!res.ok) {
			actionError = res.message;
			return;
		}
		let message = t('rules.applied', { count: res.data.categorised });
		if (res.data.settled > 0)
			message += ' ' + t('rules.appliedSettled', { count: res.data.settled });
		toast.success(message);
	}
</script>

<svelte:head>
	<title>{pageTitle(t('rules.title'))}</title>
</svelte:head>

<h1 class="mb-2 text-3xl font-semibold tracking-tight">{t('rules.title')}</h1>
<p class="mb-1 text-sm text-muted-foreground">{t('rules.intro')}</p>
<p class="mb-6 text-sm text-muted-foreground">
	{household ? t('rules.scopeHousehold', { household: household.name }) : t('rules.scopePersonal')}
</p>

<FormError message={error} />
<FormError message={actionError} />

{#if loaded}
	<div class="flex flex-col gap-6">
		{#if editing}
			<Card.Root>
				<Card.Header>
					<Card.Title>{editing === 'new' ? t('rules.new') : t('rules.edit')}</Card.Title>
				</Card.Header>
				<Card.Content>
					{#key editing === 'new' ? 'new' : editing.id}
						<RuleForm
							rule={editing === 'new' ? undefined : editing}
							householdId={household?.id}
							accounts={ruleAccounts}
							{categories}
							{charges}
							currencyHint={household?.referenceCurrency}
							{prefill}
							onsaved={saved}
							oncancel={() => {
								editing = null;
								prefill = undefined;
							}}
						/>
					{/key}
				</Card.Content>
			</Card.Root>
		{:else}
			<div class="flex flex-wrap items-center gap-2">
				<Button onclick={() => (editing = 'new')}>{t('rules.new')}</Button>
				<Button variant="outline" disabled={busy} onclick={apply}>{t('rules.apply')}</Button>
			</div>
			<p class="-mt-4 text-xs text-muted-foreground">{t('rules.applyHint')}</p>
		{/if}

		{#if !editing}
			<Card.Root>
				<Card.Content class="flex flex-col gap-1">
					<label class="font-medium" for="auto-apply">{t('rules.auto.label')}</label>
					<select
						id="auto-apply"
						class={SELECT_CLASS}
						value={autoApply}
						disabled={busy}
						onchange={async (e) => {
							const box = e.currentTarget;
							// a refused change puts the choice back as the server has it
							if (!(await setAutoApply(box.value as AutoApply))) box.value = autoApply;
						}}
					>
						{#each AUTO_APPLY as mode (mode)}
							<option value={mode}>{t(`rules.auto.mode.${mode}`)}</option>
						{/each}
					</select>
					<p class="text-sm text-muted-foreground">
						{household ? t('rules.auto.hintHousehold') : t('rules.auto.hint')}
					</p>
				</Card.Content>
			</Card.Root>
		{/if}

		{#if suggested.length > 0 && !editing}
			<section class="space-y-3" aria-labelledby="rules-suggested">
				<h2 id="rules-suggested" class="text-lg font-semibold">{t('rules.suggested.title')}</h2>
				<p class="text-sm text-muted-foreground">{t('rules.suggested.hint')}</p>
				<Card.Root class="gap-0 divide-y overflow-hidden py-0">
					{#each suggested as s (`${s.householdId ?? ''}|${s.merchantKey}|${s.sign}`)}
						<div class="flex items-center justify-between gap-3 px-4 py-3">
							<div class="min-w-0">
								<p class="truncate font-medium">{s.merchant}</p>
								<p class="text-sm text-muted-foreground">
									{t('rules.suggested.detail', {
										count: s.count,
										percent: s.agreement,
										category: categoryName.get(s.categoryId) ?? '…'
									})}
									{#if s.uncategorised > 0}
										· {t('rules.suggested.waiting', { count: s.uncategorised })}
									{/if}
								</p>
							</div>
							<Button size="sm" disabled={busy} onclick={() => createSuggested(s)}>
								{t('rules.suggested.create')}
							</Button>
						</div>
					{/each}
				</Card.Root>
			</section>
		{/if}

		{#if rules.length === 0}
			<p class="text-sm text-muted-foreground">{t('rules.empty')}</p>
		{:else}
			<Card.Root class="gap-0 divide-y overflow-hidden py-0">
				{#each rules as r, i (r.id)}
					<div class="flex items-start gap-3 px-4 py-3">
						<div class="flex flex-col">
							<Button
								variant="ghost"
								size="icon"
								class="size-7"
								disabled={busy || i === 0}
								aria-label={t('rules.moveUp')}
								onclick={() => move(i, -1)}
							>
								<ArrowUpIcon class="size-4" />
							</Button>
							<Button
								variant="ghost"
								size="icon"
								class="size-7"
								disabled={busy || i === rules.length - 1}
								aria-label={t('rules.moveDown')}
								onclick={() => move(i, 1)}
							>
								<ArrowDownIcon class="size-4" />
							</Button>
						</div>
						<div class="min-w-0 flex-1">
							<p class="font-medium">{r.name}</p>
							<p class="text-sm text-muted-foreground">{summary(r)}</p>
						</div>
						<div class="flex shrink-0 flex-wrap items-center justify-end gap-1">
							{#if confirming === r.id}
								<span class="text-xs">{t('rules.confirmDelete')}</span>
								<Button
									variant="destructive"
									size="sm"
									disabled={busy}
									onclick={() => remove(r.id)}
								>
									{t('rules.delete')}
								</Button>
								<Button variant="ghost" size="sm" onclick={() => (confirming = null)}>
									{t('common.cancel')}
								</Button>
							{:else}
								<Button variant="ghost" size="sm" onclick={() => (editing = r)}>
									{t('rules.edit')}
								</Button>
								<Button variant="ghost" size="sm" onclick={() => (confirming = r.id)}>
									{t('rules.delete')}
								</Button>
							{/if}
						</div>
					</div>
				{/each}
			</Card.Root>
		{/if}
	</div>
{:else if !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
