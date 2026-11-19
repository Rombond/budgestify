<script lang="ts">
	import { goto, replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api, API_BASE } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Separator } from '#lib/components/ui/separator/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, session } from '#lib/session.svelte.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	let login = $state('');
	let password = $state('');
	let busy = $state(false);
	let error = $state('');

	// an OIDC callback failure arrives as ?error=<code>: show it once, then drop it from the URL
	onMount(() => {
		const code = page.url.searchParams.get('error');
		if (code) {
			toast.error(errorMessage(code));
			replaceState(resolve('/(auth)/login'), {});
		}
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const {
				data: user,
				error: err,
				response
			} = await api.POST('/auth/login', { body: { login, password } });
			if (!user) {
				error = errorMessage(err?.code, response);
				return;
			}
			session.loggedIn(user);
			await goto(resolve('/(app)'), { replaceState: true });
		} catch {
			error = t('error.network');
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head>
	<title>{pageTitle(t('auth.login.pageTitle'))}</title>
</svelte:head>

<header class="space-y-2">
	<h1 class="text-3xl font-semibold tracking-tight">{t('auth.login.title')}</h1>
	<p class="text-muted-foreground">{t('auth.login.subtitle')}</p>
</header>

<form class="flex flex-col gap-5" onsubmit={submit}>
	<FormError message={error} />
	<div class="grid gap-2">
		<Label for="login">{t('auth.field.login')}</Label>
		<Input id="login" bind:value={login} autocomplete="username" autocapitalize="none" required />
	</div>
	<div class="grid gap-2">
		<Label for="password">{t('auth.field.password')}</Label>
		<Input
			id="password"
			type="password"
			bind:value={password}
			autocomplete="current-password"
			required
		/>
	</div>
	<Button type="submit" size="lg" class="h-11" disabled={busy}>{t('auth.login.submit')}</Button>
</form>

{#if data.providers.oidc}
	<div class="flex items-center gap-3 text-xs text-muted-foreground">
		<Separator class="flex-1" />
		{t('auth.login.or')}
		<Separator class="flex-1" />
	</div>
	<!-- a full browser navigation: the server redirects to the identity provider -->
	<Button href="{API_BASE}/auth/oidc/login" data-sveltekit-reload variant="outline" class="h-11">
		{t('auth.login.oidc')}
	</Button>
{/if}
