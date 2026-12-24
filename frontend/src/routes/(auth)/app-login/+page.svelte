<script lang="ts">
	// The end of a native app's OIDC login (ADR 0023): nothing reaches the app until the person says they started it.
	import { page } from '$app/state';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';

	const flow = page.url.searchParams.get('state') ?? '';
	let busy = $state(false);
	let error = $state('');
	let appUrl = $state('');

	async function confirm() {
		busy = true;
		error = '';
		const res = await request(api.POST('/auth/oidc/app', { body: { state: flow } }));
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		appUrl = res.data.url; // stays on screen as a link, for a browser that does not open the app by itself
		location.assign(appUrl);
	}
</script>

<svelte:head>
	<title>{pageTitle(t('appLogin.title'))}</title>
</svelte:head>

<header class="space-y-2">
	<h1 class="text-3xl font-semibold tracking-tight">{t('appLogin.title')}</h1>
	<p class="text-muted-foreground">{t('appLogin.subtitle')}</p>
</header>

<div class="flex flex-col gap-3">
	<FormError message={error} />
	{#if appUrl}
		<Button href={appUrl} size="lg" class="h-11">{t('appLogin.open')}</Button>
	{:else}
		<Button size="lg" class="h-11" disabled={busy || !flow} onclick={confirm}>
			{t('appLogin.confirm')}
		</Button>
		<Button href="budgestify://auth?error=oidc_failed" variant="outline" class="h-11">
			{t('common.cancel')}
		</Button>
	{/if}
</div>
