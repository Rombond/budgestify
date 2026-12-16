<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Account, Transaction } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	/** Links an ordinary line as a Transfer, with one of the lines that could be its other leg. */
	let {
		transaction,
		accounts,
		onlinked
	}: { transaction: Transaction; accounts: Account[]; onlinked: () => void } = $props();

	let candidates = $state<Transaction[] | null>(null);
	let error = $state('');
	let busy = $state(false);

	$effect(() => {
		const id = transaction.id;
		let stale = false;
		candidates = null;
		error = '';
		void request(
			api.GET('/transactions/{transactionId}/transfer-candidates', {
				params: { path: { transactionId: id } }
			})
		).then((res) => {
			if (stale) return;
			if (res.ok) candidates = res.data;
			else error = res.code === 'conflict' ? t('tx.link.impossible') : res.message;
		});
		return () => {
			stale = true;
		};
	});

	async function link(otherTransactionId?: string) {
		busy = true;
		error = '';
		const res = await request(
			api.PUT('/transactions/{transactionId}/transfer-link', {
				params: { path: { transactionId: transaction.id } },
				body: otherTransactionId ? { otherTransactionId } : {}
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('tx.link.done'));
		onlinked();
	}
</script>

<div class="flex flex-col gap-3 rounded-lg bg-muted/50 p-4 text-sm">
	<p class="font-medium">{t('tx.link.title')}</p>
	<FormError message={error} />
	{#if candidates}
		{#if candidates.length === 0}
			<p class="text-muted-foreground">{t('tx.link.none')}</p>
		{:else}
			<p class="text-muted-foreground">{t('tx.link.hint')}</p>
			<ul class="divide-y">
				{#each candidates as c (c.id)}
					<li class="flex flex-wrap items-center gap-3 py-2">
						<span class="flex min-w-0 flex-1 flex-col">
							<span class="truncate font-medium">
								{c.description || t('tx.title')}
							</span>
							<span class="text-xs text-muted-foreground">
								{formatDate(`${c.date}T00:00:00`)} · {accounts.find((a) => a.id === c.accountId)
									?.name ?? ''}
							</span>
						</span>
						<span class="tabular-nums">{formatMoney(minorOf(c.amount), c.amount.currency)}</span>
						<Button size="sm" disabled={busy} onclick={() => link(c.id)}>
							{t('tx.link.link')}
						</Button>
					</li>
				{/each}
			</ul>
		{/if}
		<div class="border-t pt-3">
			<Button size="sm" variant="outline" disabled={busy} onclick={() => link()}>
				{t('tx.link.elsewhere')}
			</Button>
			<p class="mt-1 text-xs text-muted-foreground">{t('tx.link.elsewhereHint')}</p>
		</div>
	{:else if !error}
		<p class="text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
	{/if}
</div>
