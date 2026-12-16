<script lang="ts">
	import { api } from '#lib/api/client.js';
	import CategorySelect from '#lib/components/app/category-select.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { CategoryOption } from '#lib/ledger/categories.js';
	import { SELECT_CLASS, type Account, loadCategories } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import {
		amountPlaceholder,
		amountText,
		minorOf,
		parseAmount,
		toMoney
	} from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import {
		hasCondition,
		type Rule,
		type RuleInput,
		type RulePreview,
		type RuleSign
	} from '#lib/ledger/rules.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import type { components } from '#lib/api/schema.js';

	type Charge = components['schemas']['RecurringCharge'];

	const PREVIEW_DELAY_MS = 400;

	let {
		rule,
		householdId,
		accounts,
		categories,
		charges,
		currencyHint = 'EUR',
		prefill,
		onsaved,
		oncancel
	}: {
		/** The rule to edit; absent to create one. */
		rule?: Rule;
		/** The Household of a new rule; absent for a personal one. */
		householdId?: string;
		accounts: Account[];
		categories: CategoryOption[];
		/** Recurring charges the rule may settle a due item of. */
		charges: Charge[];
		/** Currency offered when nothing else decides it. */
		currencyHint?: string;
		/** Starting conditions of a new rule (from a transaction). */
		prefill?: { contains: string; accountId: string; sign: RuleSign; merchantKey?: string }; // householdId is the page's business
		onsaved: (r: Rule) => void;
		oncancel: () => void;
	} = $props();

	const currencies = $derived([...new Set(accounts.map((a) => a.currency))].sort());

	// the form starts from the props once; it does not follow later changes of them
	const start = (() => {
		const cur = rule?.amountMin?.currency ?? rule?.amountMax?.currency;
		const text = (m?: { minor: string | number; currency: string }) =>
			m ? amountText(minorOf(m as never), m.currency, decimalSeparator()) : '';
		return {
			name: rule?.name ?? '',
			contains: rule?.contains ?? prefill?.contains ?? '',
			startsWith: rule?.startsWith ?? '',
			merchantKey: rule?.merchantKey ?? prefill?.merchantKey ?? '',
			accountId:
				[rule?.accountId, prefill?.accountId].find(
					(id) => id && accounts.some((a) => a.id === id)
				) ?? '',
			sign: (rule?.sign ?? prefill?.sign ?? 'any') as RuleSign,
			currency:
				cur ?? accounts.find((a) => a.id === (prefill?.accountId ?? ''))?.currency ?? currencyHint,
			min: text(rule?.amountMin),
			max: text(rule?.amountMax),
			categoryId: rule?.categoryId ?? '',
			shareWith: rule?.shareWithHouseholdId ?? '',
			chargeId: rule?.chargeId ?? ''
		};
	})();
	let form = $state(start);
	let error = $state('');
	let busy = $state(false);

	type Conditions = Pick<
		RuleInput,
		'contains' | 'startsWith' | 'merchantKey' | 'accountId' | 'sign' | 'amountMin' | 'amountMax'
	>;

	/** The conditions the form holds, or why they cannot be sent yet. */
	function conditions(): { ok: true; body: Conditions } | { ok: false; message: string } {
		const body: Conditions = { sign: form.sign };
		if (form.contains.trim()) body.contains = form.contains.trim();
		if (form.startsWith.trim()) body.startsWith = form.startsWith.trim();
		if (form.merchantKey.trim()) body.merchantKey = form.merchantKey.trim();
		if (form.accountId) body.accountId = form.accountId;
		const bounds = [form.min.trim(), form.max.trim()];
		if (bounds.some(Boolean)) {
			if (!form.currency) return { ok: false, message: t('rules.error.currency') };
			const [min, max] = bounds.map((b) =>
				b ? parseAmount(b, form.currency, decimalSeparator()) : undefined
			);
			const bad = { ok: false, message: t('rules.error.amount') } as const;
			if (min === null || max === null || (min !== undefined && min < 0n)) return bad;
			if (max !== undefined && (max < 0n || (min !== undefined && min > max))) return bad;
			if (min !== undefined) body.amountMin = toMoney(min, form.currency);
			if (max !== undefined) body.amountMax = toMoney(max, form.currency);
		}
		return { ok: true, body };
	}

	// the live preview: what the conditions match now, refreshed shortly after the last keystroke
	let preview = $state<RulePreview | null>(null);
	$effect(() => {
		const c = conditions();
		if (!c.ok || !hasCondition(c.body)) {
			preview = null;
			return;
		}
		const body = { ...c.body, ...(householdId ? { householdId } : {}) };
		let stale = false;
		const timer = setTimeout(async () => {
			const res = await request(api.POST('/categorisation-rules/preview', { body }));
			if (!stale) preview = res.ok ? res.data : null;
		}, PREVIEW_DELAY_MS);
		return () => {
			stale = true;
			clearTimeout(timer);
		};
	});

	// the categories of the Household a sharing rule puts its lines in
	let shared = $state<CategoryOption[]>([]);
	$effect(() => {
		const hh = form.shareWith;
		shared = [];
		if (!hh) return;
		let stale = false;
		void loadCategories(hh).then((res) => {
			if (!stale && res.ok) shared = res.data;
		});
		return () => {
			stale = true;
		};
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const name =
			form.name.trim() || form.contains.trim() || form.startsWith.trim() || form.merchantKey.trim();
		if (!name) return void (error = t('rules.error.name'));
		if (!form.categoryId) return void (error = t('rules.error.category'));
		const c = conditions();
		if (!c.ok) return void (error = c.message);
		const body: RuleInput = { ...c.body, name, categoryId: form.categoryId };
		if (form.shareWith) body.shareWithHouseholdId = form.shareWith;
		else if (form.chargeId) body.chargeId = form.chargeId;
		if (!hasCondition(body)) return void (error = t('rules.error.condition'));
		if (!rule && householdId) body.householdId = householdId;
		busy = true;
		const res = rule
			? await request(
					api.PUT('/categorisation-rules/{ruleId}', { params: { path: { ruleId: rule.id } }, body })
				)
			: await request(api.POST('/categorisation-rules', { body }));
		busy = false;
		if (res.ok) onsaved(res.data);
		else error = res.message;
	}
</script>

<form class="flex flex-col gap-4" onsubmit={submit}>
	<FormError message={error} />

	<div class="grid gap-2">
		<Label for="rule-name">{t('rules.field.name')}</Label>
		<Input id="rule-name" maxlength={191} bind:value={form.name} />
	</div>

	<h3 class="text-sm font-semibold text-muted-foreground">{t('rules.conditions')}</h3>
	<div class="grid gap-4 sm:grid-cols-2">
		<div class="grid gap-2">
			<Label for="rule-contains">{t('rules.field.contains')}</Label>
			<Input id="rule-contains" maxlength={191} autocomplete="off" bind:value={form.contains} />
		</div>
		<div class="grid gap-2">
			<Label for="rule-starts">{t('rules.field.startsWith')}</Label>
			<Input id="rule-starts" maxlength={191} autocomplete="off" bind:value={form.startsWith} />
		</div>
		<div class="grid gap-2 sm:col-span-2">
			<Label for="rule-merchant">{t('rules.field.merchant')}</Label>
			<Input
				id="rule-merchant"
				maxlength={191}
				autocomplete="off"
				aria-describedby="rule-merchant-hint"
				bind:value={form.merchantKey}
			/>
			<p id="rule-merchant-hint" class="text-xs text-muted-foreground">
				{t('rules.merchantHint')}
			</p>
		</div>
		<div class="grid gap-2">
			<Label for="rule-account">{t('rules.field.account')}</Label>
			<select id="rule-account" class={SELECT_CLASS} bind:value={form.accountId}>
				<option value="">{t('rules.anyAccount')}</option>
				{#each accounts as a (a.id)}
					<option value={a.id}>{a.name} ({a.currency})</option>
				{/each}
			</select>
		</div>
		<div class="grid gap-2">
			<Label for="rule-sign">{t('rules.field.sign')}</Label>
			<select id="rule-sign" class={SELECT_CLASS} bind:value={form.sign}>
				{#each ['any', 'out', 'in'] as const as s (s)}
					<option value={s}>{t(`rules.sign.${s}`)}</option>
				{/each}
			</select>
		</div>
		<div class="grid gap-2">
			<Label for="rule-min">{t('rules.field.amountMin')}</Label>
			<Input
				id="rule-min"
				inputmode="decimal"
				autocomplete="off"
				placeholder={amountPlaceholder(form.currency, decimalSeparator())}
				bind:value={form.min}
			/>
		</div>
		<div class="grid gap-2">
			<Label for="rule-max">{t('rules.field.amountMax')}</Label>
			<Input
				id="rule-max"
				inputmode="decimal"
				autocomplete="off"
				placeholder={amountPlaceholder(form.currency, decimalSeparator())}
				bind:value={form.max}
			/>
		</div>
	</div>
	{#if form.min.trim() || form.max.trim()}
		<div class="grid gap-2">
			<Label for="rule-currency">{t('rules.field.currency')}</Label>
			<select
				id="rule-currency"
				class={SELECT_CLASS}
				aria-describedby="rule-amount-hint"
				bind:value={form.currency}
			>
				{#each currencies.includes(form.currency) ? currencies : [form.currency, ...currencies] as c (c)}
					<option value={c}>{c}</option>
				{/each}
			</select>
			<p id="rule-amount-hint" class="text-xs text-muted-foreground">{t('rules.amountHint')}</p>
		</div>
	{/if}

	{#if preview}
		<div class="rounded-lg border px-3 py-2 text-sm" aria-live="polite">
			<p class="font-medium">
				{t('rules.preview.matches', { count: preview.matches })}
				{#if preview.matches > 0}
					· {t('rules.preview.uncategorised', { count: preview.uncategorised })}
				{/if}
			</p>
			{#if preview.truncated}
				<p class="text-xs text-muted-foreground">{t('rules.preview.truncated')}</p>
			{/if}
			{#if preview.samples.length > 0}
				<ul class="mt-1 flex flex-col gap-0.5 text-xs text-muted-foreground">
					{#each preview.samples as s (s.id)}
						<li class="flex justify-between gap-2">
							<span class="truncate">{s.description || t('tx.noDescription')}</span>
							<span class="shrink-0 tabular-nums">
								{formatDate(s.date + 'T00:00:00')} · {formatMoney(
									minorOf(s.amount),
									s.amount.currency
								)}
							</span>
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}

	<h3 class="text-sm font-semibold text-muted-foreground">{t('rules.action')}</h3>
	{#if !householdId && households.list.length > 0}
		<div class="grid gap-2">
			<Label for="rule-share">{t('rules.field.share')}</Label>
			<select
				id="rule-share"
				class={SELECT_CLASS}
				bind:value={
					() => form.shareWith,
					(v) => {
						form.shareWith = v;
						form.categoryId = ''; // the category is one of where the line goes
					}
				}
			>
				<option value="">{t('rules.share.no')}</option>
				{#each households.list as h (h.id)}
					<option value={h.id}>{t('tx.select.shareWith', { household: h.name })}</option>
				{/each}
			</select>
			<p class="text-xs text-muted-foreground">{t('rules.share.hint')}</p>
		</div>
	{/if}
	<div class="grid gap-2">
		<Label for="rule-category">{t('rules.field.category')}</Label>
		<CategorySelect
			id="rule-category"
			bind:value={form.categoryId}
			options={form.shareWith ? shared : categories}
			householdId={form.shareWith || householdId}
			empty={t('rules.error.category')}
			emptyDisabled
			required
		/>
	</div>
	{#if !form.shareWith && (charges.length > 0 || form.chargeId)}
		<div class="grid gap-2">
			<Label for="rule-charge">{t('rules.field.charge')}</Label>
			<select id="rule-charge" class={SELECT_CLASS} bind:value={form.chargeId}>
				<option value="">{t('rules.noCharge')}</option>
				{#each charges as c (c.id)}
					<option value={c.id}>{c.name}</option>
				{/each}
			</select>
		</div>
	{/if}

	<div class="flex gap-2">
		<Button type="submit" disabled={busy}>{rule ? t('common.save') : t('rules.create')}</Button>
		<Button type="button" variant="ghost" onclick={oncancel}>{t('common.cancel')}</Button>
	</div>
</form>
