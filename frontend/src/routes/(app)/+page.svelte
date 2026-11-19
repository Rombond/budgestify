<script lang="ts">
	import { resolve } from '$app/paths';
	import { Button } from '#lib/components/ui/button/index.js';
	import Placeholder from '#lib/components/app/placeholder.svelte';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<svelte:head>
	<title>{pageTitle(t('nav.home'))}</title>
</svelte:head>

<Placeholder
	title={t('page.home.greeting', { name: data.user.displayName })}
	text={t('page.home.empty')}
/>

<Button class="mt-4" variant="outline" href={resolve('/(app)/budget')}>
	{t('page.home.budget')}
</Button>
