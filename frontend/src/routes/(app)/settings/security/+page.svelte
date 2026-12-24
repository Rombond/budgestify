<script lang="ts">
	import { replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import type { components } from '#lib/api/schema.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { request } from '#lib/ledger/request.js';
	import { deviceName } from '#lib/user-agent.js';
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

	const hasPassword = $derived(session.user?.hasPassword ?? true);
	let password = $state({ current: '', next: '' });
	let passwordError = $state('');

	let sessions = $state<components['schemas']['Session'][] | null>(null);
	let sessionsError = $state('');

	async function loadSessions() {
		const res = await request(api.GET('/me/sessions'));
		if (res.ok) sessions = res.data;
		else sessionsError = res.message;
	}
	void loadSessions();

	async function changePassword(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		passwordError = '';
		const res = await request(
			api.PUT('/me/password', {
				body: {
					newPassword: password.next,
					...(hasPassword ? { currentPassword: password.current } : {})
				}
			})
		);
		busy = false;
		if (!res.ok) {
			passwordError =
				res.code === 'invalid_credentials' ? t('security.password.wrong') : res.message;
			return;
		}
		password = { current: '', next: '' };
		if (session.user) session.user = { ...session.user, hasPassword: true };
		toast.success(t('security.password.changed'));
		void loadSessions();
	}

	/** Ends one session, or every one but this one. */
	async function end(sessionId?: string) {
		busy = true;
		sessionsError = '';
		const res = await request(
			sessionId
				? api.DELETE('/me/sessions/{sessionId}', { params: { path: { sessionId } } })
				: api.DELETE('/me/sessions')
		);
		busy = false;
		if (!res.ok) {
			sessionsError = res.message;
			return;
		}
		toast.success(t('security.sessions.ended'));
		void loadSessions();
	}

	let identities = $state<components['schemas']['LinkedIdentity'][] | null>(null);
	let linkPassword = $state('');
	let confirmUnlink = $state('');

	async function loadIdentities() {
		const res = await request(api.GET('/me/identities'));
		if (res.ok) identities = res.data;
		else error = res.message;
	}
	void loadIdentities();

	async function unlink(identityId: string) {
		if (confirmUnlink !== identityId) {
			confirmUnlink = identityId;
			return;
		}
		busy = true;
		error = '';
		const res = await request(
			api.DELETE('/me/identities/{identityId}', { params: { path: { identityId } } })
		);
		busy = false;
		confirmUnlink = '';
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('security.oidc.unlinked'));
		void loadIdentities();
	}

	async function link(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const {
				data,
				error: err,
				response
			} = await api.POST('/auth/oidc/link', {
				body: hasPassword ? { currentPassword: linkPassword } : {}
			});
			if (!data) {
				error =
					err?.code === 'invalid_credentials'
						? t('security.password.wrong')
						: errorMessage(err?.code, response);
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
<div class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-2 2xl:grid-cols-3">
	<Card.Root>
		<Card.Header>
			<Card.Title>{t('security.password.title')}</Card.Title>
			<Card.Description>{t('security.password.description')}</Card.Description>
		</Card.Header>
		<Card.Content>
			<form class="flex flex-col gap-4" onsubmit={changePassword}>
				<FormError message={passwordError} />
				<!-- lets a password manager update the right entry -->
				<input type="text" autocomplete="username" value={session.user?.login} hidden readonly />
				{#if hasPassword}
					<div class="grid gap-2">
						<Label for="pw-current">{t('security.password.current')}</Label>
						<Input
							id="pw-current"
							type="password"
							autocomplete="current-password"
							required
							bind:value={password.current}
						/>
					</div>
				{/if}
				<div class="grid gap-2">
					<Label for="pw-new">{t('security.password.new')}</Label>
					<Input
						id="pw-new"
						type="password"
						autocomplete="new-password"
						required
						minlength={8}
						aria-describedby="pw-hint"
						bind:value={password.next}
					/>
					<p id="pw-hint" class="text-xs text-muted-foreground">{t('auth.field.passwordHint')}</p>
				</div>
				<Button type="submit" class="self-start" disabled={busy}>
					{t('security.password.submit')}
				</Button>
			</form>
		</Card.Content>
	</Card.Root>

	<Card.Root>
		<Card.Header>
			<Card.Title>{t('security.sessions.title')}</Card.Title>
			<Card.Description>{t('security.sessions.description')}</Card.Description>
		</Card.Header>
		<Card.Content class="flex flex-col gap-4">
			<FormError message={sessionsError} />
			{#if sessions}
				<ul class="divide-y">
					{#each sessions as s (s.id)}
						<li class="flex flex-wrap items-center gap-3 py-3">
							<span class="flex min-w-0 flex-1 flex-col">
								<span class="truncate font-medium" title={s.userAgent}>
									{s.deviceName ?? deviceName(s.userAgent) ?? t('security.sessions.unknown')}
								</span>
								<span class="text-xs text-muted-foreground">
									{t('security.sessions.seen', {
										date: formatDate(s.lastSeenAt, { dateStyle: 'medium', timeStyle: 'short' }),
										since: formatDate(s.createdAt)
									})}
								</span>
							</span>
							{#if s.current}
								<Badge variant="secondary">{t('security.sessions.current')}</Badge>
							{:else}
								<Button size="sm" variant="outline" disabled={busy} onclick={() => end(s.id)}>
									{t('security.sessions.end')}
								</Button>
							{/if}
						</li>
					{/each}
				</ul>
				{#if sessions.some((s) => !s.current)}
					<Button variant="outline" class="self-start" disabled={busy} onclick={() => end()}>
						{t('security.sessions.endOthers')}
					</Button>
				{/if}
			{:else if !sessionsError}
				<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
			{/if}
		</Card.Content>
	</Card.Root>

	<Card.Root>
		<Card.Header>
			<Card.Title>{t('security.oidc.title')}</Card.Title>
			<Card.Description>{t('security.oidc.description')}</Card.Description>
		</Card.Header>
		<Card.Content class="flex flex-col gap-4">
			<FormError message={error} />
			{#if identities?.length}
				<ul class="divide-y">
					{#each identities as i (i.id)}
						<li class="flex flex-wrap items-center gap-3 py-3">
							<span class="flex min-w-0 flex-1 flex-col">
								<span class="truncate font-medium">{i.name ?? t('security.oidc.unnamed')}</span>
								<span class="text-xs break-words text-muted-foreground">
									{t('security.oidc.since', { issuer: i.issuer, date: formatDate(i.createdAt) })}
								</span>
							</span>
							<Button
								size="sm"
								variant={confirmUnlink === i.id ? 'destructive' : 'outline'}
								disabled={busy}
								onclick={() => unlink(i.id)}
							>
								{confirmUnlink === i.id
									? t('security.oidc.confirmUnlink')
									: t('security.oidc.unlink')}
							</Button>
						</li>
					{/each}
				</ul>
			{:else if identities}
				<p class="text-sm text-muted-foreground">{t('security.oidc.empty')}</p>
			{/if}
			{#await providers}
				<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
			{:then p}
				{#if p?.oidc}
					<form class="flex flex-col gap-4" onsubmit={link}>
						{#if hasPassword}
							<input
								type="text"
								autocomplete="username"
								value={session.user?.login}
								hidden
								readonly
							/>
							<div class="grid gap-2">
								<Label for="link-password">{t('security.password.current')}</Label>
								<Input
									id="link-password"
									type="password"
									autocomplete="current-password"
									required
									bind:value={linkPassword}
								/>
							</div>
						{/if}
						<Button type="submit" class="self-start" disabled={busy}>
							{t('security.oidc.link')}
						</Button>
					</form>
				{:else}
					<p class="text-sm text-muted-foreground">{t('security.oidc.disabled')}</p>
				{/if}
			{/await}
		</Card.Content>
	</Card.Root>
</div>
