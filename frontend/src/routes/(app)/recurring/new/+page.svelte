<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import ChargeForm from '#lib/components/app/charge-form.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { loadAccounts, type Account } from '#lib/ledger/data.js';
	import type { RecurringCharge } from '#lib/ledger/recurring.js';

	let accounts = $state<Account[] | null>(null);
	let error = $state('');

	void loadAccounts().then((res) => {
		if (res.ok) accounts = res.data.filter((a) => !a.archived);
		else error = res.message;
	});

	function saved(c: RecurringCharge) {
		toast.success(t('recurring.created'));
		void goto(resolve('/(app)/recurring/[chargeId]', { chargeId: c.id }));
	}
</script>

<svelte:head>
	<title>{pageTitle(t('recurring.new'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('recurring.new')}</h1>
<FormError message={error} />
{#if accounts}
	<Card.Root class="rounded-2xl border-none shadow-sm">
		<Card.Content>
			<ChargeForm {accounts} onsaved={saved} />
		</Card.Content>
	</Card.Root>
{:else if !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
