<script lang="ts">
	// Local registration, shared by /setup (first User, no invitation) and /register (with an invitation).
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import FormError from './form-error.svelte';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, session } from '#lib/session.svelte.js';

	let { invitation, submitLabel }: { invitation?: string; submitLabel: string } = $props();

	let login = $state('');
	let displayName = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const {
				data,
				error: err,
				response
			} = await api.POST('/auth/register', {
				body: { login, displayName, password, locale: i18n.tag, invitation }
			});
			if (!data) {
				error = errorMessage(err?.code, response);
				return;
			}
			session.loggedIn(data);
			await goto(resolve('/(app)'), { replaceState: true });
		} catch {
			error = t('error.network');
		} finally {
			busy = false;
		}
	}
</script>

<form class="flex flex-col gap-5" onsubmit={submit}>
	<FormError message={error} />
	<div class="grid gap-2">
		<Label for="login">{t('auth.field.login')}</Label>
		<Input
			id="login"
			bind:value={login}
			autocomplete="username"
			autocapitalize="none"
			required
			pattern={'[A-Za-z0-9][A-Za-z0-9._@\\-]{1,63}'}
			aria-describedby="login-hint"
		/>
		<p id="login-hint" class="text-xs text-muted-foreground">{t('auth.field.loginHint')}</p>
	</div>
	<div class="grid gap-2">
		<Label for="displayName">{t('auth.field.displayName')}</Label>
		<Input id="displayName" bind:value={displayName} autocomplete="name" required maxlength={100} />
	</div>
	<div class="grid gap-2">
		<Label for="password">{t('auth.field.password')}</Label>
		<Input
			id="password"
			type="password"
			bind:value={password}
			autocomplete="new-password"
			required
			minlength={8}
			aria-describedby="password-hint"
		/>
		<p id="password-hint" class="text-xs text-muted-foreground">{t('auth.field.passwordHint')}</p>
	</div>
	<Button type="submit" size="lg" class="h-11" disabled={busy}>{submitLabel}</Button>
</form>
