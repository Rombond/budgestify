<script lang="ts">
	import { replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import RegisterForm from '#lib/components/app/register-form.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { tokenOf } from '#lib/link-token.js';

	// the token is dropped from the address bar at once, so it stays out of screenshots
	let invitation = $state(tokenOf(page.url, 'invite'));
	const clean = () => replaceState(resolve('/(auth)/register'), {});
	onMount(() => {
		if (invitation) clean();
	});
	// another link opened in this tab: only the part after the # changes, so the page is not loaded again
	function onhashchange() {
		const next = tokenOf(new URL(location.href), 'invite');
		if (!next) return;
		invitation = next;
		clean();
	}
</script>

<svelte:window {onhashchange} />

<svelte:head>
	<title>{pageTitle(t('auth.register.pageTitle'))}</title>
</svelte:head>

<header class="space-y-2">
	<h1 class="text-3xl font-semibold tracking-tight">{t('auth.register.title')}</h1>
	<p class="text-muted-foreground">{t('auth.register.subtitle')}</p>
</header>

{#if invitation}
	<RegisterForm {invitation} submitLabel={t('auth.register.submit')} />
{:else}
	<FormError message={t('auth.register.noInvitation')} />
{/if}

<Button href={resolve('/(auth)/login')} variant="link" class="self-start px-0">
	{t('auth.toLogin')}
</Button>
