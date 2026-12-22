<script lang="ts">
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import CategorySelect from '#lib/components/app/category-select.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { CategoryOption } from '#lib/ledger/categories.js';
	import {
		loadCategories,
		loadMembers,
		SELECT_CLASS,
		today,
		type Account,
		type Member,
		type Transaction
	} from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import {
		amountText,
		amountPlaceholder,
		minorOf,
		parseAmount,
		toMoney
	} from '#lib/ledger/money.js';
	import { session } from '#lib/session.svelte.js';
	import { addTag, parseTags } from '#lib/ledger/tags.js';
	import { changed } from '#lib/ledger/changed.js';
	import { request } from '#lib/ledger/request.js';

	type TransactionInput = components['schemas']['TransactionInput'];

	let {
		accounts,
		transaction,
		accountId: initialAccountId = '',
		onsaved
	}: {
		/** Accounts that can take a line (not archived). */
		accounts: Account[];
		/** The line to edit; absent to record a new one. */
		transaction?: Transaction;
		/** Preselected Account of a new line. */
		accountId?: string;
		onsaved: (tx: Transaction) => void;
	} = $props();

	// the form starts from the props once; it does not follow later changes of them
	const start = (() => {
		const tx = transaction;
		const minor = tx ? minorOf(tx.amount) : 0n;
		return {
			accountId: tx?.accountId ?? (initialAccountId || accounts[0]?.id || ''),
			kind: minor > 0n ? 'income' : 'spending',
			amount: tx
				? amountText(minor < 0n ? -minor : minor, tx.amount.currency, decimalSeparator())
				: '',
			date: tx?.date ?? today(),
			description: tx?.description ?? '',
			categoryId: tx?.categoryId ?? '',
			shared: tx?.shared ?? false,
			sharedHouseholdId: tx?.householdId ?? households.selected?.id ?? '',
			personalChargeUserId: tx?.personalChargeUserId ?? '',
			note: tx?.note ?? '',
			tags: (tx?.tags ?? []).join(', ')
		};
	})();
	let form = $state(start);

	let categories = $state<CategoryOption[]>([]);
	let members = $state<Member[]>([]);
	let error = $state('');
	// only a Household admin changes or removes a Personal charge already set (ADR 0004)
	const keepsCharge = $derived(
		Boolean(transaction?.personalChargeUserId) &&
			!members.some((m) => m.userId === session.user?.id && m.role === 'admin')
	);
	let busy = $state(false);

	const account = $derived(accounts.find((a) => a.id === form.accountId));
	// a Shared line on another Member's personal Account: that Account is not in the User's list, and only the
	// line's owner may change its Account, `shared` or Household (ADR 0004), so those are left out of the update
	const foreign = $derived(
		Boolean(transaction && !accounts.some((a) => a.id === transaction.accountId))
	);
	const currency = $derived(foreign ? transaction?.amount.currency : account?.currency);
	const joint = $derived(Boolean(account?.householdId));
	// a personal line of the User may be Shared with one of their Households
	const canShare = $derived(!foreign && !joint && households.list.length > 0);
	// the line's Household as the server sees it: the joint Account's, the one it is Shared with, or its current one
	const lineHousehold = $derived(
		foreign
			? transaction?.householdId
			: (account?.householdId ??
					(form.shared ? form.sharedHouseholdId || undefined : transaction?.householdId))
	);
	// a category of another tree (after a change of Household) is kept and flagged, never cleared silently
	const categoryElsewhere = $derived(
		Boolean(
			form.categoryId && categories.length && !categories.some((c) => c.id === form.categoryId)
		)
	);

	// the category tree follows the line's Household (personal tree otherwise)
	$effect(() => {
		const hh = lineHousehold;
		let stale = false;
		void loadCategories(hh).then((res) => {
			if (!stale) categories = res.ok ? res.data : [];
		});
		return () => {
			stale = true;
		};
	});

	// the tags already used, proposed under the field
	let known = $state<string[]>([]);
	$effect(() => {
		const hh = lineHousehold;
		let stale = false;
		void request(api.GET('/tags', { params: { query: hh ? { householdId: hh } : {} } })).then(
			(res) => {
				if (!stale && res.ok) known = res.data;
			}
		);
		return () => {
			stale = true;
		};
	});
	const proposed = $derived(known.filter((k) => !parseTags(form.tags).includes(k)).slice(0, 8));

	// a joint Account's Members, for the Personal charge marker
	$effect(() => {
		const hh = joint ? account?.householdId : undefined;
		members = [];
		if (!hh) return;
		let stale = false;
		void loadMembers(hh).then((res) => {
			if (!stale && res.ok) members = res.data;
		});
		return () => {
			stale = true;
		};
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const accountId = foreign ? transaction?.accountId : account?.id;
		if (!accountId || !currency) {
			error = t('tx.error.account');
			return;
		}
		const parsed = parseAmount(form.amount, currency, decimalSeparator());
		if (parsed === null || parsed <= 0n) {
			error = t('tx.error.amount');
			return;
		}
		if (categoryElsewhere) {
			error = t('tx.error.category');
			return;
		}
		const body: TransactionInput = {
			accountId,
			amount: toMoney(form.kind === 'spending' ? -parsed : parsed, currency),
			date: form.date,
			description: form.description.trim(),
			note: form.note.trim(),
			tags: parseTags(form.tags)
		};
		if (form.categoryId) body.categoryId = form.categoryId;
		if (joint) {
			const charge = changed(transaction?.personalChargeUserId, form.personalChargeUserId);
			if (charge !== undefined) body.personalChargeUserId = charge;
		} else if (canShare) {
			body.shared = form.shared;
			if (form.shared) {
				if (!form.sharedHouseholdId) {
					error = t('tx.error.household');
					return;
				}
				body.householdId = form.sharedHouseholdId;
			}
		}
		busy = true;
		const res = transaction
			? await request(
					api.PUT('/transactions/{transactionId}', {
						params: { path: { transactionId: transaction.id } },
						body
					})
				)
			: await request(api.POST('/transactions', { body }));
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
			<Label for="tx-account">{t('tx.field.account')}</Label>
			<select
				id="tx-account"
				class={SELECT_CLASS}
				bind:value={form.accountId}
				disabled={foreign || Boolean(transaction?.transferId)}
				required
			>
				{#if foreign}
					<option value={form.accountId}>{t('tx.otherMemberAccount')}</option>
				{/if}
				{#each accounts as a (a.id)}
					<option value={a.id}>{a.name} ({a.currency})</option>
				{/each}
			</select>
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

		<div class="grid gap-4 sm:grid-cols-2">
			<div class="grid gap-2">
				<Label for="tx-amount">
					{t('tx.field.amount')}{#if currency}&nbsp;({currency}){/if}
				</Label>
				<Input
					id="tx-amount"
					inputmode="decimal"
					autocomplete="off"
					required
					placeholder={currency ? amountPlaceholder(currency, decimalSeparator()) : ''}
					bind:value={form.amount}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="tx-date">{t('tx.field.date')}</Label>
				<Input id="tx-date" type="date" required bind:value={form.date} />
			</div>
		</div>

		<div class="grid gap-2">
			<Label for="tx-description">{t('tx.field.description')}</Label>
			<Input id="tx-description" maxlength={500} bind:value={form.description} />
		</div>

		<div class="grid gap-2">
			<Label for="tx-category">{t('tx.field.category')}</Label>
			<CategorySelect
				id="tx-category"
				bind:value={form.categoryId}
				options={categories}
				householdId={lineHousehold}
				empty={t('tx.noCategory')}
				elsewhere={categoryElsewhere ? t('tx.categoryElsewhere') : undefined}
				describedby={categoryElsewhere ? 'tx-category-hint' : undefined}
				oncreated={(list) => (categories = list)}
			/>
			{#if categoryElsewhere}
				<p id="tx-category-hint" class="text-xs text-destructive">{t('tx.error.category')}</p>
			{/if}
		</div>

		{#if joint}
			<div class="grid gap-2">
				<Label for="tx-charge">{t('tx.field.personalCharge')}</Label>
				<select
					id="tx-charge"
					class={SELECT_CLASS}
					bind:value={form.personalChargeUserId}
					aria-describedby="tx-charge-hint"
				>
					<option value="" disabled={keepsCharge}>{t('tx.personalCharge.none')}</option>
					{#each members as m (m.userId)}
						<option value={m.userId}>{m.displayName}</option>
					{/each}
				</select>
				<p id="tx-charge-hint" class="text-xs text-muted-foreground">
					{t(keepsCharge ? 'tx.personalCharge.adminOnly' : 'tx.personalCharge.hint')}
				</p>
			</div>
		{:else if canShare}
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

		<div class="grid gap-2">
			<Label for="tx-note">{t('tx.field.note')}</Label>
			<textarea
				id="tx-note"
				class="min-h-20 rounded-md border border-input bg-transparent px-2.5 py-2 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 dark:bg-input/30"
				maxlength={2000}
				bind:value={form.note}></textarea>
		</div>

		<div class="grid gap-2">
			<Label for="tx-tags">{t('tx.field.tags')}</Label>
			<Input
				id="tx-tags"
				maxlength={500}
				autocomplete="off"
				placeholder={t('tx.field.tagsHint')}
				bind:value={form.tags}
			/>
			{#if proposed.length > 0}
				<div class="flex flex-wrap gap-1" role="group" aria-label={t('tx.field.tagsKnown')}>
					{#each proposed as tag (tag)}
						<Button
							type="button"
							size="sm"
							variant="secondary"
							onclick={() => (form.tags = addTag(form.tags, tag))}
						>
							#{tag}
						</Button>
					{/each}
				</div>
			{/if}
		</div>

		<Button type="submit" class="@3xl:col-span-full @3xl:justify-self-start" disabled={busy}>
			{transaction ? t('common.save') : t('tx.create')}
		</Button>
	</form>
</div>
