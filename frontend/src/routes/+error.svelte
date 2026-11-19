<script lang="ts">
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';

	const notFound = $derived(page.status === 404);
	const title = $derived(notFound ? t('error.notFoundTitle') : t('error.title'));
	// the message of a 503 from the guard is already translated; other failures get the generic one
	const message = $derived(
		notFound ? t('error.notFound') : page.status === 503 ? t('error.network') : t('error.generic')
	);
</script>

<svelte:head>
	<title>{pageTitle(title)}</title>
</svelte:head>

<main
	id="main"
	class="mx-auto flex min-h-svh w-full max-w-sm flex-col justify-center gap-6 px-4 py-10"
>
	<p class="text-5xl font-semibold tracking-tight text-primary tabular-nums">{page.status}</p>
	<header class="space-y-2">
		<h1 class="text-3xl font-semibold tracking-tight">{title}</h1>
		<p class="text-muted-foreground">{message}</p>
	</header>
	{#if notFound}
		<Button href={resolve('/(app)')} size="lg" class="h-11">{t('error.home')}</Button>
	{:else}
		<!-- a full reload re-runs the guard against the server -->
		<Button size="lg" class="h-11" onclick={() => location.reload()}>{t('error.retry')}</Button>
	{/if}
</main>
