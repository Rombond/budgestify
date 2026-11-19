<script lang="ts">
	import Placeholder from '#lib/components/app/placeholder.svelte';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
</script>

<svelte:head>
	<title>{pageTitle(t('nav.accounts'))}</title>
</svelte:head>

<Placeholder title={t('nav.accounts')} text={t('page.accounts.empty')} />
