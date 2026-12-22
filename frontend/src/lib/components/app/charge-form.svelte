<script lang="ts">
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import CategorySelect from '#lib/components/app/category-select.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatDate, formatMoney } from '#lib/i18n/format.js';
	import { i18n, t, type Key } from '#lib/i18n/index.svelte.js';
	import { regionCurrency } from '#lib/i18n/region.js';
	import type { CategoryOption } from '#lib/ledger/categories.js';
	import { loadCategories, SELECT_CLASS, today, type Account } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import {
		amountText,
		amountPlaceholder,
		knownCurrency,
		minorOf,
		parseAmount,
		toMoney
	} from '#lib/ledger/money.js';
	import {
		canSetAside,
		DATE_MAX,
		DATE_MIN,
		DEFAULT_GRACE_DAYS,
		nextAmount,
		type RecurringCharge,
		type Schedule
	} from '#lib/ledger/recurring.js';
	import { request, type Result } from '#lib/ledger/request.js';

	type ChargeInput = components['schemas']['RecurringChargeInput'];
	const UNITS: Schedule['unit'][] = ['day', 'week', 'month', 'year'];
	const DAY_MODES: NonNullable<Schedule['dayMode']>[] = ['fixed', 'last_day', 'last_business_day'];

	let {
		accounts,
		charge,
		draft,
		submitter,
		submitLabel,
		mayRestructure = true,
		onsaved
	}: {
		/** Accounts that can take a charge (not archived). */
		accounts: Account[];
		/** The charge to edit; absent to create one. */
		charge?: RecurringCharge;
		/** Starting values of a new charge (a suggestion the User edits). */
		draft?: RecurringCharge;
		/** Sends the new charge somewhere else than `POST /recurring-charges`. */
		submitter?: (body: ChargeInput) => Promise<Result<RecurringCharge>>;
		submitLabel?: string;
		/**
		 * Whether the User may change the Account, `shared` or Household of the charge: its owner, or the creator of
		 * a Shared one (ADR 0004). Otherwise those stay as they are.
		 */
		mayRestructure?: boolean;
		onsaved: (c: RecurringCharge) => void;
	} = $props();

	// the form starts from the props once; it does not follow later changes of them
	const start = (() => {
		const c = charge ?? draft;
		const minor = c ? minorOf(c.amount) : 0n;
		const s = c?.schedule;
		return {
			name: c?.name ?? '',
			kind: minor > 0n ? 'income' : 'spending',
			amount: c
				? amountText(minor < 0n ? -minor : minor, c.amount.currency, decimalSeparator())
				: '',
			accountId: c ? (c.accountId ?? '') : (accounts[0]?.id ?? ''),
			currency: c?.amount.currency ?? accounts[0]?.currency ?? (regionCurrency(i18n.tag) || 'EUR'),
			categoryId: c?.categoryId ?? '',
			shared: c?.shared ?? false,
			sharedHouseholdId: c?.householdId ?? households.selected?.id ?? '',
			every: String(s?.every ?? 1),
			unit: s?.unit ?? ('month' as Schedule['unit']),
			dayMode: s?.dayMode ?? ('fixed' as NonNullable<Schedule['dayMode']>),
			start: s?.start ?? today(),
			ends: s?.end ? 'date' : s?.count ? 'count' : 'never',
			end: s?.end ?? '',
			count: String(s?.count ?? 12),
			graceDays: String(c?.graceDays ?? DEFAULT_GRACE_DAYS),
			provisionFrom: c?.provisionFrom ?? '',
			varies: c?.amountVaries ?? false,
			// a Provision start alone, from before the box existed, sets it aside too
			setAside: (c?.setAside ?? false) || !!c?.provisionFrom,
			since: 'today' as 'today' | 'date' | 'start',
			amountFrom: today()
		};
	})();
	let form = $state(start);
	const setAside = $derived(canSetAside(form) && form.setAside);

	/** The edited amount differs from the saved one, of a charge that has begun: from when does it apply? */
	const amountChanged = $derived.by(() => {
		if (!charge || charge.amount.currency !== currency || charge.schedule.start >= today())
			return false;
		const parsed = parseAmount(form.amount, currency, decimalSeparator());
		const signed = parsed === null ? null : form.kind === 'spending' ? -parsed : parsed;
		const was = minorOf(charge.amount);
		return signed !== null && signed !== 0n && signed !== was && signed < 0n === was < 0n;
	});

	// null while the tree loads
	let categories = $state<CategoryOption[] | null>(null);
	let error = $state('');
	let busy = $state(false);

	const account = $derived(accounts.find((a) => a.id === form.accountId));
	// a Shared charge on another Member's personal Account: only its owner may change the Account or sharing
	const foreign = $derived(
		Boolean(charge?.accountId && !accounts.some((a) => a.id === charge.accountId))
	);
	// the Account, sharing and Household stay as they are
	const locked = $derived(foreign || !mayRestructure);
	const currency = $derived(
		foreign
			? (charge?.amount.currency ?? '')
			: (account?.currency ?? form.currency.trim().toUpperCase())
	);
	const joint = $derived(Boolean(account?.householdId));
	const canShare = $derived(!locked && !joint && households.list.length > 0);
	const chargeHousehold = $derived(
		locked
			? charge?.householdId
			: (account?.householdId ??
					(form.shared ? form.sharedHouseholdId || undefined : charge?.householdId))
	);
	const categoryElsewhere = $derived(
		Boolean(
			form.categoryId && categories?.length && !categories.some((c) => c.id === form.categoryId)
		)
	);
	const monthly = $derived(form.unit === 'month' || form.unit === 'year');

	// the category tree follows the charge's Household (personal tree otherwise)
	// the first tree keeps (and flags) a category it lacks; after a change of Household it is cleared
	let firstTree = true;
	$effect(() => {
		const hh = chargeHousehold;
		let stale = false;
		categories = null;
		void loadCategories(hh).then((res) => {
			if (stale) return;
			const tree = res.ok ? res.data : [];
			if (!firstTree && form.categoryId && !tree.some((c) => c.id === form.categoryId)) {
				form.categoryId = '';
			}
			firstTree = false;
			categories = tree;
		});
		return () => {
			stale = true;
		};
	});

	/** Picks an Account; "no Account" then keeps the currency of the one picked before. */
	function pickAccount(id: string) {
		if (account) form.currency = account.currency;
		form.accountId = id;
	}

	// a number field binds a number (or null when empty); both kinds are read as text
	function int(value: string | number | null, min: number, max: number): number | null {
		const text = String(value ?? '').trim();
		if (!/^\d+$/.test(text)) return null;
		const n = Number(text);
		return n >= min && n <= max ? n : null;
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const fail = (key: Key, params: Record<string, number> = {}) => {
			error = t(key, params);
		};
		const name = form.name.trim();
		if (!name) return fail('recurring.error.name');
		if (!knownCurrency(currency)) return fail('recurring.error.currency');
		const parsed = parseAmount(form.amount, currency, decimalSeparator());
		if (parsed === null || parsed <= 0n) return fail('tx.error.amount');
		const every = int(form.every, 1, 1000);
		if (every === null) return fail('recurring.error.every', { min: 1, max: 1000 });
		const grace = int(form.graceDays, 0, 90);
		if (grace === null) return fail('recurring.error.grace', { min: 0, max: 90 });
		if (categoryElsewhere) return fail('tx.error.category');
		const schedule: Schedule = {
			every,
			unit: form.unit,
			dayMode: monthly ? form.dayMode : 'fixed',
			start: form.start
		};
		if (form.start < DATE_MIN || form.start > DATE_MAX) return fail('recurring.error.start');
		if (form.ends === 'date') {
			if (!form.end || form.end < form.start || form.end > DATE_MAX)
				return fail('recurring.error.end');
			schedule.end = form.end;
		} else if (form.ends === 'count') {
			const count = int(form.count, 1, 100000);
			if (count === null) return fail('recurring.error.count', { min: 1, max: 100000 });
			schedule.count = count;
		}
		if (
			setAside &&
			form.ends !== 'never' &&
			form.provisionFrom &&
			(form.provisionFrom < DATE_MIN || form.provisionFrom > DATE_MAX)
		)
			return fail('recurring.error.provisionFrom');
		const body: ChargeInput = {
			name,
			amount: toMoney(form.kind === 'spending' ? -parsed : parsed, currency),
			amountVaries: form.varies,
			setAside,
			schedule,
			graceDays: grace
		};
		if (amountChanged && form.since !== 'today') {
			if (form.since === 'date' && !form.amountFrom) return fail('recurring.error.amountFrom');
			body.amountFrom = form.since === 'start' ? form.start : form.amountFrom;
		}
		const accountId = locked ? charge?.accountId : account?.id;
		if (accountId) body.accountId = accountId;
		if (form.categoryId) body.categoryId = form.categoryId;
		// only a finite charge uses it
		if (setAside && form.ends !== 'never' && form.provisionFrom)
			body.provisionFrom = form.provisionFrom;
		if (canShare) {
			body.shared = form.shared;
			if (form.shared) {
				if (!form.sharedHouseholdId) return fail('tx.error.household');
				body.householdId = form.sharedHouseholdId;
			}
		}
		busy = true;
		const res = submitter
			? await submitter(body)
			: charge
				? await request(
						api.PUT('/recurring-charges/{chargeId}', {
							params: { path: { chargeId: charge.id } },
							body
						})
					)
				: await request(api.POST('/recurring-charges', { body }));
		busy = false;
		if (res.ok) onsaved(res.data);
		else error = res.message;
	}
</script>

<!-- two columns of fields where the form has the room -->
<div class="@container">
	<form
		class="flex flex-col gap-4 @3xl:grid @3xl:grid-cols-2 @3xl:items-start @3xl:gap-x-8 @3xl:[&>[role=alert]]:col-span-full"
		onsubmit={submit}
	>
		<FormError message={error} />

		<div class="grid gap-2">
			<Label for="rc-name">{t('recurring.field.name')}</Label>
			<Input id="rc-name" required maxlength={191} bind:value={form.name} />
		</div>

		<fieldset class="grid gap-2">
			<legend class="mb-2 text-sm font-medium">{t('tx.field.kind')}</legend>
			<div class="flex gap-4 text-sm">
				<label class="flex items-center gap-2">
					<input type="radio" name="kind" value="spending" bind:group={form.kind} />
					{t('tx.kind.spending')}
				</label>
				<label class="flex items-center gap-2">
					<input type="radio" name="kind" value="income" bind:group={form.kind} />
					{t('tx.kind.income')}
				</label>
			</div>
		</fieldset>

		<div class="grid gap-2">
			<Label for="rc-account">{t('recurring.field.account')}</Label>
			<select
				id="rc-account"
				class={SELECT_CLASS}
				bind:value={() => form.accountId, pickAccount}
				disabled={locked}
			>
				{#if foreign}
					<option value={form.accountId}>{t('tx.otherMemberAccount')}</option>
				{/if}
				<option value="">{t('recurring.noAccount')}</option>
				{#each accounts as a (a.id)}
					<option value={a.id}>{a.name} ({a.currency})</option>
				{/each}
			</select>
		</div>

		<div class="grid gap-4 sm:grid-cols-2">
			<div class="grid gap-2">
				<Label for="rc-amount">
					{t('tx.field.amount')}{#if currency}&nbsp;({currency}){/if}
				</Label>
				<Input
					id="rc-amount"
					inputmode="decimal"
					autocomplete="off"
					required
					placeholder={knownCurrency(currency)
						? amountPlaceholder(currency, decimalSeparator())
						: ''}
					bind:value={form.amount}
				/>
			</div>
			{#if !account && !locked}
				<div class="grid gap-2">
					<Label for="rc-currency">{t('recurring.field.currency')}</Label>
					<Input
						id="rc-currency"
						required
						maxlength={3}
						autocomplete="off"
						bind:value={form.currency}
					/>
				</div>
			{/if}
		</div>

		<label class="-mt-2 flex items-center gap-2 text-sm">
			<input type="checkbox" bind:checked={form.varies} />
			{t('recurring.field.varies')}
		</label>
		{#if amountChanged}
			<fieldset class="grid gap-2 rounded-lg bg-muted/50 p-3 text-sm">
				<legend class="sr-only">{t('recurring.amountFrom.legend')}</legend>
				<p class="font-medium" aria-hidden="true">{t('recurring.amountFrom.legend')}</p>
				{#each ['today', 'date', 'start'] as const as s (s)}
					<label class="flex items-center gap-2">
						<input type="radio" name="since" value={s} bind:group={form.since} />
						{t(`recurring.amountFrom.${s}`)}
					</label>
				{/each}
				{#if form.since === 'date'}
					<Input
						type="date"
						class="max-w-48"
						min={DATE_MIN}
						max={DATE_MAX}
						required
						aria-label={t('recurring.amountFrom.date')}
						bind:value={form.amountFrom}
					/>
				{/if}
				<p class="text-xs text-muted-foreground">
					{t(
						form.since === 'start' ? 'recurring.amountFrom.startHint' : 'recurring.amountFrom.hint'
					)}
				</p>
			</fieldset>
		{/if}
		{#if charge && nextAmount(charge, today())}
			<p class="-mt-2 text-sm text-muted-foreground">
				{t('recurring.amounts.today', {
					amount: formatMoney(minorOf(charge.currentAmount), charge.currentAmount.currency)
				})}
			</p>
		{/if}
		{#if charge?.amounts}
			<div class="grid gap-1 text-sm">
				<p class="font-medium">{t('recurring.amounts.title')}</p>
				<ul class="text-muted-foreground">
					{#each charge.amounts as a (a.from ?? '')}
						<li class="tabular-nums">
							{a.from
								? t('recurring.amounts.from', { date: formatDate(`${a.from}T00:00:00`) })
								: t('recurring.amounts.first')}
							{formatMoney(minorOf(a.amount), a.amount.currency)}
						</li>
					{/each}
				</ul>
			</div>
		{/if}

		<div class="grid gap-2">
			<Label for="rc-category">{t('tx.field.category')}</Label>
			<CategorySelect
				id="rc-category"
				bind:value={form.categoryId}
				options={categories ?? []}
				householdId={chargeHousehold}
				empty={categories ? t('tx.noCategory') : t('common.loading')}
				elsewhere={categoryElsewhere ? t('tx.categoryElsewhere') : undefined}
				oncreated={(list) => (categories = list)}
			/>
		</div>

		<div class="grid gap-4 sm:grid-cols-3">
			<div class="grid gap-2">
				<Label for="rc-every">{t('recurring.field.every')}</Label>
				<Input id="rc-every" type="number" min={1} max={1000} required bind:value={form.every} />
			</div>
			<div class="grid gap-2">
				<Label for="rc-unit">{t('recurring.field.unit')}</Label>
				<select id="rc-unit" class={SELECT_CLASS} bind:value={form.unit}>
					{#each UNITS as u (u)}
						<option value={u}>
							{t(`recurring.unit.${u}`, { every: Number(form.every) || 1 })}
						</option>
					{/each}
				</select>
			</div>
			{#if monthly}
				<div class="grid gap-2">
					<Label for="rc-daymode">{t('recurring.field.dayMode')}</Label>
					<select id="rc-daymode" class={SELECT_CLASS} bind:value={form.dayMode}>
						{#each DAY_MODES as m (m)}
							<option value={m}>{t(`recurring.dayMode.${m}`)}</option>
						{/each}
					</select>
				</div>
			{/if}
		</div>

		<div class="grid gap-4 sm:grid-cols-2">
			<div class="grid gap-2">
				<Label for="rc-start">{t('recurring.field.start')}</Label>
				<Input
					id="rc-start"
					type="date"
					min={DATE_MIN}
					max={DATE_MAX}
					required
					bind:value={form.start}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="rc-ends">{t('recurring.field.ends')}</Label>
				<select id="rc-ends" class={SELECT_CLASS} bind:value={form.ends}>
					<option value="never">{t('recurring.ends.never')}</option>
					<option value="date">{t('recurring.ends.date')}</option>
					<option value="count">{t('recurring.ends.count')}</option>
				</select>
			</div>
			{#if form.ends === 'date'}
				<div class="grid gap-2">
					<Label for="rc-end">{t('recurring.field.end')}</Label>
					<Input
						id="rc-end"
						type="date"
						min={form.start || DATE_MIN}
						max={DATE_MAX}
						required
						bind:value={form.end}
					/>
				</div>
			{:else if form.ends === 'count'}
				<div class="grid gap-2">
					<Label for="rc-count">{t('recurring.field.count')}</Label>
					<Input
						id="rc-count"
						type="number"
						min={1}
						max={100000}
						required
						bind:value={form.count}
					/>
				</div>
			{/if}
		</div>

		{#if canSetAside(form)}
			<div class="grid gap-1 text-sm">
				<label class="flex items-center gap-2">
					<input type="checkbox" aria-describedby="rc-aside-hint" bind:checked={form.setAside} />
					{t('recurring.field.setAside')}
				</label>
				<p id="rc-aside-hint" class="text-xs text-muted-foreground">
					{t('recurring.field.setAsideHint')}
				</p>
			</div>
		{/if}
		{#if setAside && form.ends !== 'never'}
			<div class="grid gap-2">
				<Label for="rc-provision">{t('recurring.field.provisionFrom')}</Label>
				<Input
					id="rc-provision"
					type="date"
					min={DATE_MIN}
					max={form.start || DATE_MAX}
					aria-describedby="rc-provision-hint"
					bind:value={form.provisionFrom}
				/>
				<p id="rc-provision-hint" class="text-xs text-muted-foreground">
					{t('recurring.field.provisionFromHint')}
				</p>
			</div>
		{/if}

		<div class="grid gap-2">
			<Label for="rc-grace">{t('recurring.field.graceDays')}</Label>
			<Input
				id="rc-grace"
				type="number"
				min={0}
				max={90}
				required
				aria-describedby="rc-grace-hint"
				bind:value={form.graceDays}
			/>
			<p id="rc-grace-hint" class="text-xs text-muted-foreground">
				{t('recurring.field.graceHint')}
			</p>
		</div>

		{#if canShare}
			<div class="grid gap-2">
				<label class="flex items-center gap-2 text-sm font-medium">
					<input type="checkbox" bind:checked={form.shared} />
					{t('tx.field.shared')}
				</label>
				{#if form.shared}
					<select
						class={SELECT_CLASS}
						bind:value={form.sharedHouseholdId}
						aria-label={t('shell.household')}
						required
					>
						<option value="" disabled>{t('shell.household')}</option>
						{#each households.list as h (h.id)}
							<option value={h.id}>{h.name}</option>
						{/each}
					</select>
				{/if}
			</div>
		{/if}

		<Button type="submit" class="@3xl:col-span-full @3xl:justify-self-start" disabled={busy}>
			{submitLabel ?? (charge ? t('common.save') : t('recurring.create'))}
		</Button>
	</form>
</div>
