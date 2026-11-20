<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Account } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	/**
	 * What the bank reports for an Account the User manages, and, when the Account's balance differs from it, the
	 * explanation and the "Align with the bank's balance" action (ADR 0018). A short-lived difference (pending
	 * transactions) is shown quietly; one that lasted two syncs is a warning.
	 */
	let { account, onaligned }: { account: Account; onaligned: (a: Account) => void } = $props();

	let busy = $state(false);
	let error = $state('');

	const drift = $derived(account.drift ? minorOf(account.drift) : 0n);
	// the opening balance aligning would set, worked out by the API (it leaves out recent hand-typed lines)
	const newOpening = $derived(
		account.alignOpeningBalance ? minorOf(account.alignOpeningBalance) : 0n
	);
	// when aligning would change nothing, the difference is hand-typed lines of the last days
	const nothingToAlign = $derived(newOpening === minorOf(account.openingBalance));
	// a figure the bank has not refreshed for 3 days says little about today
	const STALE_MS = 3 * 24 * 3600 * 1000;
	const stale = $derived(
		account.bankBalanceAsOf
			? Date.now() - new Date(account.bankBalanceAsOf).getTime() > STALE_MS
			: false
	);

	async function align() {
		busy = true;
		error = '';
		const res = await request(
			api.POST('/accounts/{accountId}/align-balance', {
				params: { path: { accountId: account.id } }
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		// nothing was written when the opening balance was already right
		if (minorOf(res.data.openingBalance) !== minorOf(account.openingBalance)) {
			toast.success(t('accounts.drift.aligned'));
		}
		onaligned(res.data);
	}
</script>

{#if account.bankBalance && account.bankBalanceAsOf}
	<p class="text-sm text-muted-foreground">
		{t('accounts.bank.balance', {
			amount: formatMoney(minorOf(account.bankBalance), account.currency)
		})}
		·
		{t('accounts.bank.asOf', {
			date: formatDate(account.bankBalanceAsOf, { dateStyle: 'medium', timeStyle: 'short' })
		})}
	</p>
	{#if stale}
		<p class="mt-1 text-sm text-destructive">{t('accounts.bank.stale')}</p>
	{/if}
	{#if account.historyLoading}
		<p class="mt-1 text-sm text-muted-foreground">{t('accounts.drift.loading')}</p>
	{:else if drift !== 0n}
		<Alert.Root
			variant={account.driftPersistent ? 'destructive' : 'default'}
			class="mt-3 max-w-2xl"
		>
			<TriangleAlertIcon />
			<Alert.Title>
				{account.driftPersistent ? t('accounts.drift.title') : t('accounts.drift.titleSoft')}
			</Alert.Title>
			<Alert.Description class="space-y-3">
				<p>
					{t('accounts.drift.body', {
						bank: formatMoney(minorOf(account.bankBalance), account.currency),
						ledger: formatMoney(minorOf(account.balance), account.currency),
						drift: formatMoney(drift, account.currency)
					})}
				</p>
				{#if nothingToAlign}
					<p>{t('accounts.drift.recentTyped')}</p>
				{:else}
					<p>
						{t('accounts.drift.explain', { opening: formatMoney(newOpening, account.currency) })}
					</p>
					<FormError message={error} />
					<Button variant="outline" size="sm" disabled={busy} onclick={align}>
						{t('accounts.drift.align')}
					</Button>
				{/if}
			</Alert.Description>
		</Alert.Root>
	{/if}
{/if}
