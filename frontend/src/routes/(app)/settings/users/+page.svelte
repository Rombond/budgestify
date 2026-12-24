<script lang="ts">
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { withToken } from '#lib/link-token.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { request } from '#lib/ledger/request.js';
	import CopyIcon from '@lucide/svelte/icons/copy';
	import type { PageProps } from './$types';

	type ManagedUser = components['schemas']['ManagedUser'];

	let { data }: PageProps = $props();

	let users = $state<ManagedUser[] | null>(null);
	let error = $state('');
	let hours = $state('168');
	let link = $state('');
	let busy = $state(false);
	let expires = $state('');

	async function load() {
		const res = await request(api.GET('/users'));
		if (res.ok) users = res.data;
		else error = res.message;
	}
	// the User cannot change while this page is open
	// svelte-ignore state_referenced_locally
	if (data.user.isAdmin) void load();

	async function invite() {
		busy = true;
		error = '';
		const res = await request(
			api.POST('/invitations', { body: { expiresInHours: Number(hours) } })
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		link = withToken(location.origin + resolve('/(auth)/register'), 'invite', res.data.token);
		expires = formatDate(res.data.expiresAt, { dateStyle: 'medium', timeStyle: 'short' });
	}

	/** The reset link made for someone, and whose account is about to be disabled. */
	let reset = $state<{ userId: string; link: string; expires: string } | null>(null);
	let disabling = $state('');
	/** The disabled User whose banks are about to be unlinked. */
	let unlinking = $state('');

	async function resetLink(u: ManagedUser) {
		busy = true;
		error = '';
		const res = await request(
			api.POST('/users/{userId}/password-reset', { params: { path: { userId: u.id } } })
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		reset = {
			userId: u.id,
			link: withToken(location.origin + resolve('/(auth)/reset-password'), 'token', res.data.token),
			expires: formatDate(res.data.expiresAt, { dateStyle: 'medium', timeStyle: 'short' })
		};
	}

	async function setDisabled(u: ManagedUser, disabled: boolean) {
		busy = true;
		error = '';
		const res = await request(
			api.PUT('/users/{userId}', { params: { path: { userId: u.id } }, body: { disabled } })
		);
		busy = false;
		disabling = '';
		if (!res.ok) {
			error = res.message;
			return;
		}
		users = users?.map((x) => (x.id === u.id ? res.data : x)) ?? null;
		toast.success(t(disabled ? 'users.disabled' : 'users.enabled', { name: u.displayName }));
	}

	async function unlinkBanks(u: ManagedUser) {
		busy = true;
		error = '';
		const res = await request(
			api.DELETE('/users/{userId}/connections', { params: { path: { userId: u.id } } })
		);
		busy = false;
		unlinking = '';
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('users.banksUnlinked', { name: u.displayName }));
	}

	async function copy() {
		try {
			await navigator.clipboard.writeText(link);
			toast.success(t('invitations.copied'));
		} catch {
			/* clipboard refused: the link stays selectable in the field */
		}
	}
</script>

<svelte:head>
	<title>{pageTitle(t('users.title'))}</title>
</svelte:head>

<header class="mb-6 space-y-1">
	<h1 class="text-3xl font-semibold tracking-tight">{t('users.title')}</h1>
	<p class="text-muted-foreground">{t('users.subtitle')}</p>
</header>

{#if !data.user.isAdmin}
	<FormError message={t('error.forbidden')} />
{:else}
	<FormError message={error} />
	<div
		class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]"
	>
		<Card.Root>
			<Card.Header>
				<Card.Title>{t('users.invite.title')}</Card.Title>
				<Card.Description>{t('users.invite.help')}</Card.Description>
			</Card.Header>
			<Card.Content class="flex flex-col gap-4">
				<div class="flex flex-col gap-3 sm:flex-row sm:items-end">
					<div class="grid gap-2">
						<Label for="invite-ttl">{t('users.invite.validity')}</Label>
						<select id="invite-ttl" class={SELECT_CLASS} bind:value={hours}>
							<option value="24">{t('users.invite.ttl.day')}</option>
							<option value="168">{t('users.invite.ttl.week')}</option>
							<option value="720">{t('users.invite.ttl.month')}</option>
						</select>
					</div>
					<Button disabled={busy} onclick={invite}>{t('users.invite.action')}</Button>
					<Button variant="ghost" href={resolve('/(app)/more/invitations')}>
						{t('users.invite.manage')}
					</Button>
				</div>
				{#if link}
					<div class="grid gap-2 rounded-xl bg-primary/5 p-4" aria-live="polite">
						<Label for="user-invite-link">{t('invitations.link')}</Label>
						<div class="flex gap-2">
							<Input
								id="user-invite-link"
								readonly
								value={link}
								onfocus={(e) => e.currentTarget.select()}
							/>
							<Button
								variant="outline"
								size="icon-lg"
								onclick={copy}
								aria-label={t('invitations.copy')}
							>
								<CopyIcon />
							</Button>
						</div>
						<p class="text-xs text-muted-foreground">
							{t('users.invite.linkHint', { date: expires })}
						</p>
					</div>
				{/if}
			</Card.Content>
		</Card.Root>

		{#if users === null}
			{#if !error}<p class="text-sm text-muted-foreground">{t('common.loading')}</p>{/if}
		{:else}
			<Card.Root class="gap-0 divide-y overflow-hidden py-0">
				{#each users as u (u.id)}
					<div class="flex flex-wrap items-center gap-3 px-5 py-4">
						<div class="flex min-w-0 flex-1 flex-col">
							<span class="truncate font-medium">{u.displayName}</span>
							<span class="truncate text-sm text-muted-foreground">
								{u.login} · {t('users.since', { date: formatDate(u.createdAt) })}
							</span>
						</div>
						{#if u.isAdmin}<Badge>{t('users.admin')}</Badge>{/if}
						{#if u.disabled}<Badge variant="destructive">{t('users.disabledBadge')}</Badge>{/if}
						{#if u.id === data.user.id}
							<Badge variant="outline">{t('users.you')}</Badge>
						{:else if disabling === u.id}
							<p class="w-full text-sm">{t('users.confirmDisable', { name: u.displayName })}</p>
							<Button
								size="sm"
								variant="destructive"
								disabled={busy}
								onclick={() => setDisabled(u, true)}
							>
								{t('users.disable')}
							</Button>
							<Button size="sm" variant="ghost" onclick={() => (disabling = '')}>
								{t('common.cancel')}
							</Button>
						{:else if unlinking === u.id}
							<p class="w-full text-sm">{t('users.confirmUnlinkBanks', { name: u.displayName })}</p>
							<Button
								size="sm"
								variant="destructive"
								disabled={busy}
								onclick={() => unlinkBanks(u)}
							>
								{t('users.unlinkBanks')}
							</Button>
							<Button size="sm" variant="ghost" onclick={() => (unlinking = '')}>
								{t('common.cancel')}
							</Button>
						{:else if u.disabled}
							<Button size="sm" variant="outline" onclick={() => (unlinking = u.id)}>
								{t('users.unlinkBanks')}
							</Button>
							<Button
								size="sm"
								variant="outline"
								disabled={busy}
								onclick={() => setDisabled(u, false)}
							>
								{t('users.enable')}
							</Button>
						{:else}
							<Button size="sm" variant="outline" disabled={busy} onclick={() => resetLink(u)}>
								{t('users.resetPassword')}
							</Button>
							<Button size="sm" variant="outline" onclick={() => (disabling = u.id)}>
								{t('users.disable')}
							</Button>
						{/if}
						{#if reset?.userId === u.id}
							<div class="grid w-full gap-2 rounded-xl bg-primary/5 p-4" aria-live="polite">
								<Label for="reset-link">{t('users.resetLink')}</Label>
								<Input
									id="reset-link"
									readonly
									value={reset.link}
									onfocus={(e) => e.currentTarget.select()}
								/>
								<p class="text-xs text-muted-foreground">
									{t('users.resetHint', { name: u.displayName, date: reset.expires })}
								</p>
							</div>
						{/if}
					</div>
				{/each}
			</Card.Root>
		{/if}
	</div>
{/if}
