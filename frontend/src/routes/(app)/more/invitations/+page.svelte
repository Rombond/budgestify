<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/session.svelte.js';
	import { toast } from 'svelte-sonner';
	import CopyIcon from '@lucide/svelte/icons/copy';
	import type { PageProps } from './$types';

	type Invitation = components['schemas']['Invitation'];

	let { data }: PageProps = $props();

	let invitations = $state<Invitation[] | null>(null);
	let hours = $state(168);
	let link = $state('');
	let error = $state('');
	let busy = $state(false);

	const STATUS_VARIANT = {
		pending: 'default',
		used: 'secondary',
		expired: 'outline',
		revoked: 'outline'
	} as const;

	async function load() {
		try {
			const { data: list, error: err, response } = await api.GET('/invitations');
			if (list) invitations = list;
			else error = errorMessage(err?.code, response);
		} catch {
			error = t('error.network');
		}
	}

	// the User cannot change while this page is open
	// svelte-ignore state_referenced_locally
	if (data.user.isAdmin) void load();

	async function create(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const {
				data: created,
				error: err,
				response
			} = await api.POST('/invitations', { body: { expiresInHours: hours } });
			if (!created) {
				error = errorMessage(err?.code, response);
				return;
			}
			link = `${location.origin}${resolve('/(auth)/register')}?invite=${encodeURIComponent(created.token)}`;
			await load();
		} catch {
			error = t('error.network');
		} finally {
			busy = false;
		}
	}

	async function copy() {
		try {
			await navigator.clipboard.writeText(link);
			toast.success(t('invitations.copied'));
		} catch {
			/* clipboard refused: the link stays selectable in the field */
		}
	}

	async function revoke(id: string) {
		error = '';
		try {
			const { error: err, response } = await api.DELETE('/invitations/{invitationId}', {
				params: { path: { invitationId: id } }
			});
			if (err) {
				error = errorMessage(err.code, response);
				return;
			}
		} catch {
			error = t('error.network');
			return;
		}
		toast.success(t('invitations.revoked'));
		await load();
	}
</script>

<svelte:head>
	<title>{pageTitle(t('invitations.title'))}</title>
</svelte:head>

<header class="mb-6 space-y-1">
	<h1 class="text-3xl font-semibold tracking-tight">{t('invitations.title')}</h1>
	<p class="text-muted-foreground">{t('invitations.subtitle')}</p>
</header>

{#if !data.user.isAdmin}
	<FormError message={t('error.forbidden')} />
{:else}
	<div class="flex flex-col gap-6">
		<FormError message={error} />

		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Content>
				<form class="flex flex-col gap-4 sm:flex-row sm:items-end" onsubmit={create}>
					<div class="grid flex-1 gap-2">
						<Label for="ttl">{t('invitations.ttl')}</Label>
						<Input
							id="ttl"
							type="number"
							inputmode="numeric"
							min={1}
							max={720}
							required
							bind:value={hours}
							aria-describedby="ttl-hint"
						/>
						<p id="ttl-hint" class="text-xs text-muted-foreground">{t('invitations.ttlHint')}</p>
					</div>
					<Button type="submit" disabled={busy} class="sm:mb-6">{t('invitations.create')}</Button>
				</form>

				{#if link}
					<div class="mt-6 grid gap-2 rounded-xl bg-primary/5 p-4">
						<Label for="invite-link">{t('invitations.link')}</Label>
						<div class="flex gap-2">
							<Input
								id="invite-link"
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
						<p class="text-xs text-muted-foreground">{t('invitations.linkHint')}</p>
					</div>
				{/if}
			</Card.Content>
		</Card.Root>

		{#if invitations === null}
			<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
		{:else if invitations.length === 0}
			<p class="text-sm text-muted-foreground">{t('invitations.empty')}</p>
		{:else}
			<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
				{#each invitations as inv (inv.id)}
					<div class="flex items-center gap-3 px-5 py-4">
						<div class="flex min-w-0 flex-1 flex-col gap-1">
							<Badge variant={STATUS_VARIANT[inv.status]}>
								{t(`invitations.status.${inv.status}`)}
							</Badge>
							<span class="text-sm text-muted-foreground">
								{t('invitations.createdAt', { date: formatDate(inv.createdAt) })} · {t(
									'invitations.expires',
									{ date: formatDate(inv.expiresAt, { dateStyle: 'medium', timeStyle: 'short' }) }
								)}
							</span>
						</div>
						{#if inv.status === 'pending'}
							<Button variant="ghost" size="sm" onclick={() => revoke(inv.id)}>
								{t('invitations.revoke')}
							</Button>
						{/if}
					</div>
				{/each}
			</Card.Root>
		{/if}
	</div>
{/if}
