<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { toast } from 'svelte-sonner';
	import EntryForm from '#lib/components/app/entry-form.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { loadAccounts, type Account, type Transaction } from '#lib/ledger/data.js';

	let accounts = $state<Account[] | null>(null);
	let error = $state('');
	const accountId = $derived(page.url.searchParams.get('account') ?? '');
	// a preselected Account that is gone, archived or not visible
	const missing = $derived(
		Boolean(accountId && accounts && !accounts.some((a) => a.id === accountId))
	);

	void loadAccounts().then((res) => {
		if (res.ok) accounts = res.data.filter((a) => !a.archived);
		else error = res.message;
	});

	function saved(tx: Transaction) {
		toast.success(t('tx.created'));
		void goto(resolve('/(app)/accounts/[accountId]', { accountId: tx.accountId }));
	}
</script>

<svelte:head>
	<title>{pageTitle(t('tx.new'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('tx.new')}</h1>
<FormError message={error} />
{#if accounts}
	{#if accounts.length === 0}
		<p class="text-sm text-muted-foreground">{t('tx.noAccount')}</p>
	{:else}
		{#if missing}
			<p class="mb-4 text-sm text-muted-foreground">{t('tx.preselectedMissing')}</p>
		{/if}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Content>
				<!-- a new ?account starts a new form -->
				{#key accountId}
					<EntryForm {accounts} accountId={missing ? '' : accountId} onsaved={saved} />
				{/key}
			</Card.Content>
		</Card.Root>
	{/if}
{:else if !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
