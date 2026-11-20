<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import SecurityPicker from '#lib/components/app/security-picker.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { t, type Key } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS, today, type Account } from '#lib/ledger/data.js';
	import { amountPlaceholder } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { OPERATION_KINDS, operationFields } from '#lib/portfolio/format.js';
	import { conflictMessage } from '#lib/portfolio/messages.js';
	import {
		buildOperation,
		emptyForm,
		formOf,
		type Operation,
		type Security
	} from '#lib/portfolio/operation.js';

	/** Records an Operation, or edits `editing`. A sale the holdings cannot cover comes back as a 409. */
	let {
		account,
		known,
		editing = null,
		fed = false,
		onfound,
		ondone,
		oncancel
	}: {
		account: Account;
		known: Map<string, Security>;
		editing?: Operation | null;
		/** The Account's Positions come from its bank connection: buys, sales and splits cannot be recorded. */
		fed?: boolean;
		onfound: (securities: Security[]) => void;
		ondone: () => void;
		oncancel: () => void;
	} = $props();

	const decimal = decimalSeparator();
	// the form is re-created per Operation being edited (the parent keys it)
	// svelte-ignore state_referenced_locally
	let form = $state(editing ? formOf(editing, decimal) : emptyForm(today()));
	let error = $state('');
	let busy = $state(false);

	const fields = $derived(operationFields(form.kind));
	const currency = $derived(
		(fields.security ? known.get(form.securityId)?.currency : undefined) ?? account.currency
	);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const built = buildOperation(form, currency, decimal, today());
		if (!built.ok) {
			error = t(built.error);
			return;
		}
		busy = true;
		const path = { params: { path: { accountId: account.id } } };
		const res = await request(
			editing
				? api.PUT('/accounts/{accountId}/operations/{operationId}', {
						params: { path: { accountId: account.id, operationId: editing.id } },
						body: built.input
					})
				: api.POST('/accounts/{accountId}/operations', { ...path, body: built.input })
		);
		busy = false;
		if (!res.ok) {
			error = conflictMessage(res);
			return;
		}
		toast.success(t('invest.op.saved'));
		ondone();
	}
</script>

<form class="flex flex-col gap-4 rounded-2xl border p-4" onsubmit={submit}>
	<h3 class="font-medium">{editing ? t('invest.op.edit') : t('invest.op.new')}</h3>
	<FormError message={error} />
	<div class="grid gap-4 sm:grid-cols-2">
		<div class="grid gap-2">
			<Label for="op-kind">{t('invest.field.kind')}</Label>
			<select id="op-kind" class={SELECT_CLASS} bind:value={form.kind}>
				{#each OPERATION_KINDS.filter((k) => !fed || !['buy', 'sell', 'split'].includes(k)) as k (k)}
					<option value={k}>{t(`invest.op.kind.${k}` as Key)}</option>
				{/each}
			</select>
		</div>
		<div class="grid gap-2">
			<Label for="op-date">{t('invest.field.date')}</Label>
			<Input id="op-date" type="date" required max={today()} bind:value={form.date} />
		</div>
		{#if fields.security}
			<div class="grid gap-2 sm:col-span-2">
				<Label for="op-security">{t('invest.field.security')}</Label>
				<SecurityPicker bind:value={form.securityId} {known} {onfound} />
			</div>
		{/if}
		{#if fields.quantity}
			<div class="grid gap-2">
				<Label for="op-quantity">
					{form.kind === 'split' ? t('invest.field.ratio') : t('invest.field.quantity')}
				</Label>
				<Input id="op-quantity" inputmode="decimal" required bind:value={form.quantity} />
			</div>
		{/if}
		{#if fields.price}
			<div class="grid gap-2">
				<Label for="op-price">{t('invest.field.price')}</Label>
				<Input id="op-price" inputmode="decimal" required bind:value={form.price} />
			</div>
		{/if}
		{#if fields.amount}
			<div class="grid gap-2">
				<Label for="op-amount">{t('invest.field.amount')}</Label>
				<Input
					id="op-amount"
					inputmode="decimal"
					required
					placeholder={amountPlaceholder(currency, decimalSeparator())}
					bind:value={form.amount}
				/>
			</div>
		{/if}
		{#if fields.fees}
			<div class="grid gap-2">
				<Label for="op-fees">{t('invest.field.fees')}</Label>
				<Input
					id="op-fees"
					inputmode="decimal"
					placeholder={amountPlaceholder(currency, decimalSeparator())}
					bind:value={form.fees}
				/>
			</div>
		{/if}
	</div>
	<p class="text-xs text-muted-foreground">{t('invest.field.currency', { currency })}</p>
	<div class="flex gap-2">
		<Button type="submit" disabled={busy}>
			{editing ? t('invest.op.save') : t('invest.op.add')}
		</Button>
		<Button type="button" variant="ghost" onclick={oncancel}>{t('common.cancel')}</Button>
	</div>
</form>
