<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { toast } from 'svelte-sonner';
	import FormError from '#lib/components/app/form-error.svelte';
	import TransferForm from '#lib/components/app/transfer-form.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { loadAccounts, type Account } from '#lib/ledger/data.js';

	let accounts = $state<Account[] | null>(null);
	let error = $state('');
	const fromAccountId = $derived(page.url.searchParams.get('from') ?? '');
	// a preselected Account that is gone, archived or not visible
	const missing = $derived(
		Boolean(fromAccountId && accounts && !accounts.some((a) => a.id === fromAccountId))
	);

	void loadAccounts().then((res) => {
		if (res.ok) accounts = res.data.filter((a) => !a.archived);
		else error = res.message;
	});
</script>

<svelte:head>
	<title>{pageTitle(t('transfer.title'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('transfer.title')}</h1>
<FormError message={error} />
{#if accounts}
	{#if accounts.length < 2}
		<p class="text-sm text-muted-foreground">{t('transfer.needTwo')}</p>
	{:else}
		{#if missing}
			<p class="mb-4 text-sm text-muted-foreground">{t('tx.preselectedMissing')}</p>
		{/if}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Content>
				<!-- a new ?from starts a new form -->
				{#key fromAccountId}
					<TransferForm
						{accounts}
						fromAccountId={missing ? '' : fromAccountId}
						onsaved={(tr) => {
							toast.success(t('transfer.created'));
							void goto(resolve('/(app)/accounts/[accountId]', { accountId: tr.out.accountId }));
						}}
					/>
				{/key}
			</Card.Content>
		</Card.Root>
	{/if}
{:else if !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
