<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import AccountAppearance from '#lib/components/app/account-appearance.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS, type Account } from '#lib/ledger/data.js';
	import { amountText, minorOf, parseAmount, toMoney } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	type AccountType = components['schemas']['AccountType'];
	type Subtype = components['schemas']['InvestmentSubtype'];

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
	const SUBTYPES: Subtype[] = ['tfsa', 'rrsp', 'fhsa', 'non_registered', 'crypto', 'other'];

	/** Edits an Account (PUT /accounts/{id}); its currency and owner never change here. */
	let {
		account,
		onsaved,
		oncancel
	}: { account: Account; onsaved: (a: Account) => void; oncancel: () => void } = $props();

	// the form edits a copy, taken when it opens
	// svelte-ignore state_referenced_locally
	let form = $state({
		name: account.name,
		type: account.type,
		subtype: (account.investmentSubtype ?? '') as Subtype | '',
		opening: amountText(minorOf(account.openingBalance), account.currency, decimalSeparator()),
		hidden: account.hidden,
		archived: account.archived,
		color: account.color,
		icon: account.icon as string
	});
	let error = $state('');
	let busy = $state(false);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const opening = parseAmount(form.opening || '0', account.currency, decimalSeparator());
		if (opening === null) {
			error = t('accounts.error.openingBalance');
			return;
		}
		busy = true;
		const res = await request(
			api.PUT('/accounts/{accountId}', {
				params: { path: { accountId: account.id } },
				body: {
					name: form.name.trim(),
					type: form.type,
					...(form.type === 'investment' && form.subtype
						? { investmentSubtype: form.subtype }
						: {}),
					currency: account.currency,
					openingBalance: toMoney(opening, account.currency),
					hidden: form.hidden,
					archived: form.archived,
					color: form.color,
					icon: form.icon as components['schemas']['AccountIcon']
				}
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('accounts.saved'));
		onsaved(res.data);
	}
</script>

<Card.Root class="mb-6 rounded-2xl border-none shadow-sm">
	<Card.Header>
		<Card.Title>{t('accounts.edit.title')}</Card.Title>
	</Card.Header>
	<Card.Content>
		<form class="flex flex-col gap-4" onsubmit={save}>
			<FormError message={error} />
			<div class="grid gap-2">
				<Label for="edit-name">{t('accounts.field.name')}</Label>
				<Input id="edit-name" required maxlength={100} bind:value={form.name} />
			</div>
			<div class="grid gap-4 sm:grid-cols-2">
				<div class="grid gap-2">
					<Label for="edit-type">{t('accounts.field.type')}</Label>
					<select id="edit-type" class={SELECT_CLASS} bind:value={form.type}>
						{#each TYPES as type (type)}
							<option value={type}>{t(`accounts.type.${type}`)}</option>
						{/each}
					</select>
				</div>
				{#if form.type === 'investment'}
					<div class="grid gap-2">
						<Label for="edit-subtype">{t('accounts.field.subtype')}</Label>
						<select id="edit-subtype" class={SELECT_CLASS} bind:value={form.subtype}>
							<option value="">{t('accounts.subtype.none')}</option>
							{#each SUBTYPES as s (s)}
								<option value={s}>{t(`accounts.subtype.${s}`)}</option>
							{/each}
						</select>
					</div>
				{/if}
			</div>
			<div class="grid gap-4 sm:grid-cols-2">
				<div class="grid gap-2">
					<Label for="edit-opening">
						{t('accounts.field.openingBalance')} ({account.currency})
					</Label>
					<Input
						id="edit-opening"
						inputmode="decimal"
						autocomplete="off"
						bind:value={form.opening}
					/>
				</div>
			</div>
			<AccountAppearance bind:color={form.color} bind:icon={form.icon} type={form.type} explicit />
			<div class="flex flex-col gap-2 text-sm font-medium">
				<label class="flex items-center gap-2">
					<input type="checkbox" bind:checked={form.hidden} />
					{t('accounts.field.hidden')}
				</label>
				<label class="flex items-center gap-2">
					<input type="checkbox" bind:checked={form.archived} />
					{t('accounts.field.archived')}
				</label>
			</div>
			<div class="flex gap-2">
				<Button type="submit" disabled={busy}>{t('common.save')}</Button>
				<Button type="button" variant="ghost" onclick={oncancel}>{t('common.cancel')}</Button>
			</div>
		</form>
	</Card.Content>
</Card.Root>
