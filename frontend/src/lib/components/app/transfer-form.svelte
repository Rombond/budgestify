<script lang="ts">
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS, today, type Account } from '#lib/ledger/data.js';
	import { amountPlaceholder, parseAmount, parseRate, toMoney } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	type Transfer = components['schemas']['Transfer'];
	type TransferInput = components['schemas']['TransferInput'];

	let {
		accounts,
		fromAccountId = '',
		onsaved
	}: {
		accounts: Account[];
		fromAccountId?: string;
		onsaved: (transfer: Transfer) => void;
	} = $props();

	const initialFrom = (() => fromAccountId || accounts[0]?.id || '')();
	// the form starts from the props once
	// svelte-ignore state_referenced_locally
	let form = $state({
		from: initialFrom,
		to: accounts.find((a) => a.id !== initialFrom)?.id ?? '',
		amount: '',
		rate: '',
		date: today(),
		description: '',
		note: ''
	});
	let error = $state('');
	let busy = $state(false);

	const from = $derived(accounts.find((a) => a.id === form.from));
	const to = $derived(accounts.find((a) => a.id === form.to));
	const needsRate = $derived(Boolean(from && to && from.currency !== to.currency));

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		if (!from || !to || from.id === to.id) {
			error = t('transfer.error.accounts');
			return;
		}
		const amount = parseAmount(form.amount, from.currency, decimalSeparator());
		if (amount === null || amount <= 0n) {
			error = t('tx.error.amount');
			return;
		}
		const body: TransferInput = {
			fromAccountId: from.id,
			toAccountId: to.id,
			amount: toMoney(amount, from.currency),
			date: form.date,
			description: form.description.trim(),
			note: form.note.trim()
		};
		if (needsRate) {
			const rate = parseRate(form.rate);
			if (!rate) {
				error = t('transfer.error.rate');
				return;
			}
			body.rate = rate;
		}
		busy = true;
		const res = await request(api.POST('/transfers', { body }));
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

		<div class="grid gap-4 sm:grid-cols-2">
			<div class="grid gap-2">
				<Label for="tr-from">{t('transfer.from')}</Label>
				<select id="tr-from" class={SELECT_CLASS} bind:value={form.from} required>
					{#each accounts as a (a.id)}
						<option value={a.id}>{a.name} ({a.currency})</option>
					{/each}
				</select>
			</div>
			<div class="grid gap-2">
				<Label for="tr-to">{t('transfer.to')}</Label>
				<select id="tr-to" class={SELECT_CLASS} bind:value={form.to} required>
					{#each accounts as a (a.id)}
						<option value={a.id} disabled={a.id === form.from}>{a.name} ({a.currency})</option>
					{/each}
				</select>
			</div>
		</div>

		<div class="grid gap-4 sm:grid-cols-2">
			<div class="grid gap-2">
				<Label for="tr-amount">
					{t('tx.field.amount')}{#if from}&nbsp;({from.currency}){/if}
				</Label>
				<Input
					id="tr-amount"
					inputmode="decimal"
					autocomplete="off"
					required
					placeholder={from ? amountPlaceholder(from.currency, decimalSeparator()) : ''}
					bind:value={form.amount}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="tr-date">{t('tx.field.date')}</Label>
				<Input id="tr-date" type="date" required bind:value={form.date} />
			</div>
		</div>

		{#if needsRate && from && to}
			<div class="grid gap-2">
				<Label for="tr-rate">{t('transfer.rate')}</Label>
				<Input
					id="tr-rate"
					inputmode="decimal"
					autocomplete="off"
					required
					bind:value={form.rate}
					aria-describedby="tr-rate-hint"
				/>
				<p id="tr-rate-hint" class="text-xs text-muted-foreground">
					{t('transfer.rateHint', { from: from.currency, to: to.currency })}
				</p>
			</div>
		{/if}

		<div class="grid gap-2">
			<Label for="tr-description">{t('tx.field.description')}</Label>
			<Input id="tr-description" maxlength={500} bind:value={form.description} />
		</div>
		<div class="grid gap-2">
			<Label for="tr-note">{t('tx.field.note')}</Label>
			<Input id="tr-note" maxlength={2000} bind:value={form.note} />
		</div>

		<Button type="submit" class="@3xl:col-span-full @3xl:justify-self-start" disabled={busy}>
			{t('transfer.create')}
		</Button>
	</form>
</div>
