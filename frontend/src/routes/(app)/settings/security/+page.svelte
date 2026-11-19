<script lang="ts">
	import { replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, session } from '#lib/session.svelte.js';

	const providers = session.loadProviders().catch(() => null);
	let busy = $state(false);
	let error = $state('');

	// the end of a link flow comes back here as ?linked=1 or ?error=<code>: show it once, then drop it
	onMount(() => {
		const q = page.url.searchParams;
		if (q.has('linked')) toast.success(t('security.oidc.linked'));
		else if (q.has('error')) toast.error(errorMessage(q.get('error') ?? undefined));
		else return;
		replaceState(resolve('/(app)/settings/security'), {});
	});

	async function link() {
		busy = true;
		error = '';
		try {
			const { data, error: err, response } = await api.POST('/auth/oidc/link');
			if (!data) {
				error = errorMessage(err?.code, response);
				busy = false;
				return;
			}
			// the identity provider is another origin: a full navigation, not a client-side route
			location.assign(data.url);
		} catch {
			error = t('error.network');
			busy = false;
		}
	}
</script>

<svelte:head>
	<title>{pageTitle(t('security.title'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('security.title')}</h1>
<Card.Root class="rounded-2xl border-none shadow-sm">
	<Card.Header>
		<Card.Title>{t('security.oidc.title')}</Card.Title>
		<Card.Description>{t('security.oidc.description')}</Card.Description>
	</Card.Header>
	<Card.Content class="flex flex-col items-start gap-4">
		<FormError message={error} />
		{#await providers}
			<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
		{:then p}
			{#if p?.oidc}
				<Button onclick={link} disabled={busy}>{t('security.oidc.link')}</Button>
			{:else}
				<p class="text-sm text-muted-foreground">{t('security.oidc.disabled')}</p>
			{/if}
		{/await}
	</Card.Content>
</Card.Root>
