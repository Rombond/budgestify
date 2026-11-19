<script lang="ts">
	import Placeholder from '#lib/components/app/placeholder.svelte';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
</script>

<svelte:head>
	<title>{pageTitle(t('nav.transactions'))}</title>
</svelte:head>

<Placeholder title={t('nav.transactions')} text={t('page.transactions.empty')} />
