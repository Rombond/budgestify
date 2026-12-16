<script lang="ts">
	import { goto, replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';

	// read once: the token is then dropped from the URL so it stays out of history and screenshots
	const token = page.url.searchParams.get('token') ?? '';
	onMount(() => {
		if (token) replaceState(resolve('/(auth)/reset-password'), {});
	});

	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		const res = await request(api.POST('/auth/password-reset', { body: { token, password } }));
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('reset.done'));
		await goto(resolve('/(auth)/login'), { replaceState: true });
	}
</script>

<svelte:head>
	<title>{pageTitle(t('reset.title'))}</title>
</svelte:head>

<header class="space-y-2">
	<h1 class="text-3xl font-semibold tracking-tight">{t('reset.title')}</h1>
	<p class="text-muted-foreground">{t('reset.subtitle')}</p>
</header>

{#if token}
	<form class="flex flex-col gap-5" onsubmit={submit}>
		<FormError message={error} />
		<div class="grid gap-2">
			<Label for="password">{t('security.password.new')}</Label>
			<Input
				id="password"
				type="password"
				autocomplete="new-password"
				required
				minlength={8}
				aria-describedby="password-hint"
				bind:value={password}
			/>
			<p id="password-hint" class="text-xs text-muted-foreground">{t('auth.field.passwordHint')}</p>
		</div>
		<Button type="submit" size="lg" class="h-11" disabled={busy}>{t('reset.submit')}</Button>
	</form>
{:else}
	<FormError message={t('error.reset_invalid')} />
{/if}

<Button href={resolve('/(auth)/login')} variant="link" class="self-start px-0">
	{t('auth.toLogin')}
</Button>
