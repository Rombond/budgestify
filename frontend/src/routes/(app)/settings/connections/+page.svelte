<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { SvelteSet } from 'svelte/reactivity';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { undecidedCount, type BankConnection } from '#lib/connections/mapping.js';
	import { openLink } from '#lib/connections/plaid.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import LandmarkIcon from '@lucide/svelte/icons/landmark';

	let connections = $state<BankConnection[] | null>(null);
	let loadError = $state('');
	let error = $state('');
	let busy = $state(false);
	/** The connections a sync or removal is running on. */
	const working = new SvelteSet<string>();
	let confirming = $state('');
	/** A link flow waiting for a public token typed by hand: the server runs its test connector (no Plaid). */
	let devLink = $state<{ updating: string } | null>(null);
	let devToken = $state('');

	async function load() {
		const res = await request(api.GET('/connections'));
		if (res.ok) {
			connections = res.data;
			loadError = '';
		} else loadError = res.message;
	}
	void load();

	/** Starts a link flow: a new bank, or (updating set) a new login for a connection. */
	async function connect(updating = '') {
		busy = true;
		error = '';
		try {
			const res = await request(
				updating
					? api.POST('/connections/{connectionId}/link-token', {
							params: { path: { connectionId: updating } }
						})
					: api.POST('/connections/link-token')
			);
			if (!res.ok) {
				error = res.message;
				return;
			}
			const token = res.data.linkToken;
			if (res.data.connector === 'fake') {
				devLink = { updating };
				devToken = '';
				return;
			}
			let outcome;
			try {
				outcome = await openLink(token);
			} catch {
				error = t('bank.error.linkScript');
				return;
			}
			if ('publicToken' in outcome) await finishLink(outcome.publicToken, updating);
			else if ('failed' in outcome) error = t('bank.error.linkFailed');
		} finally {
			busy = false;
		}
	}

	async function finishLink(publicToken: string, updating: string) {
		if (updating) {
			await sync(updating);
			return;
		}
		const res = await request(api.POST('/connections', { body: { publicToken } }));
		if (!res.ok) {
			error = res.message;
			return;
		}
		const path = resolve('/(app)/settings/connections/[connectionId]', {
			connectionId: res.data.id
		});
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- path is resolved, only the query is added
		await goto(`${path}?new=1`);
	}

	async function submitDev(e: SubmitEvent) {
		e.preventDefault();
		if (!devLink) return;
		const { updating } = devLink;
		busy = true;
		error = '';
		devLink = null;
		try {
			await finishLink(devToken.trim() || 'unused', updating);
		} finally {
			busy = false;
		}
	}

	async function sync(id: string) {
		working.add(id);
		error = '';
		const res = await request(
			api.POST('/connections/{connectionId}/sync', { params: { path: { connectionId: id } } })
		);
		working.delete(id);
		if (res.ok) {
			const r = res.data;
			toast.success(
				t('bank.sync.done', { added: r.added, updated: r.updated, removed: r.removed })
			);
		} else {
			error = res.message;
			// the stored status may have changed (login_required, error)
		}
		await load();
	}

	async function remove(id: string, thenConnect = false) {
		working.add(id);
		error = '';
		const res = await request(
			api.DELETE('/connections/{connectionId}', { params: { path: { connectionId: id } } })
		);
		working.delete(id);
		confirming = '';
		if (res.ok) toast.success(t('bank.removed'));
		else error = res.message;
		await load();
		// the token can no longer be read: the bank is linked again from scratch
		if (res.ok && thenConnect) await connect();
	}

	const statusVariant = {
		ok: 'secondary',
		login_required: 'destructive',
		error: 'destructive'
	} as const;
</script>

<svelte:head>
	<title>{pageTitle(t('bank.title'))}</title>
</svelte:head>

<div class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<h1 class="text-3xl font-semibold tracking-tight">{t('bank.title')}</h1>
	<Button onclick={() => connect()} disabled={busy || connections === null}>
		{busy ? t('common.loading') : t('bank.connect')}
	</Button>
</div>
<p class="mb-6 text-sm text-muted-foreground">{t('bank.description')}</p>

<FormError message={error} />

{#if devLink}
	<Card.Root class="mb-6 rounded-2xl border-none shadow-sm">
		<Card.Header>
			<Card.Title>{t('bank.dev.title')}</Card.Title>
			<Card.Description>{t('bank.dev.description')}</Card.Description>
		</Card.Header>
		<Card.Content>
			<form class="flex flex-col gap-3 sm:flex-row sm:items-end" onsubmit={submitDev}>
				{#if !devLink.updating}
					<div class="flex-1 space-y-2">
						<Label for="dev-token">{t('bank.dev.publicToken')}</Label>
						<Input id="dev-token" bind:value={devToken} required autocomplete="off" />
					</div>
				{/if}
				<div class="flex gap-2">
					<Button type="submit">{t('bank.dev.continue')}</Button>
					<Button type="button" variant="ghost" onclick={() => (devLink = null)}>
						{t('common.cancel')}
					</Button>
				</div>
			</form>
		</Card.Content>
	</Card.Root>
{/if}

{#if loadError}
	<FormError message={loadError} />
	<Button variant="outline" onclick={load}>{t('error.retry')}</Button>
{:else if connections === null}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{:else if connections.length === 0}
	<Card.Root class="rounded-2xl border-none shadow-sm">
		<Card.Content class="flex flex-col items-center gap-3 py-10 text-center">
			<LandmarkIcon class="size-8 text-muted-foreground" />
			<p class="font-medium">{t('bank.empty.title')}</p>
			<p class="max-w-md text-sm text-muted-foreground">{t('bank.empty.description')}</p>
		</Card.Content>
	</Card.Root>
{:else}
	<ul class="flex flex-col gap-4">
		{#each connections as c (c.id)}
			{@const undecided = undecidedCount(c)}
			<li>
				<Card.Root class="rounded-2xl border-none shadow-sm">
					<Card.Header>
						<Card.Title class="flex flex-wrap items-center gap-2">
							{c.institutionName}
							<Badge variant={statusVariant[c.status]}>{t(`bank.status.${c.status}`)}</Badge>
						</Card.Title>
						<Card.Description>
							{c.lastSyncAt
								? t('bank.lastSync', {
										date: formatDate(c.lastSyncAt, { dateStyle: 'medium', timeStyle: 'short' })
									})
								: t('bank.neverSynced')}
							· {t('bank.accountsCount', { count: c.accounts.length })}
						</Card.Description>
					</Card.Header>
					<Card.Content class="flex flex-col gap-3">
						{#if c.errorCode === 'TOKEN_UNREADABLE'}
							<p class="text-sm">{t('error.relink_required')}</p>
						{:else if c.status === 'login_required'}
							<p class="text-sm">{t('bank.loginRequired')}</p>
						{:else if c.status === 'error'}
							<p class="text-sm">
								{t('bank.failed')}{c.errorCode ? ` (${c.errorCode})` : ''}
							</p>
						{/if}
						{#if undecided > 0}
							<p class="text-sm">{t('bank.undecided', { count: undecided })}</p>
						{/if}
						{#if c.skipped > 0}
							<p class="text-sm text-muted-foreground">
								{t('bank.skipped', { count: c.skipped })}{c.skipReason ? ` (${c.skipReason})` : ''}
							</p>
						{/if}
						<div class="flex flex-wrap items-center gap-2">
							{#if confirming === c.id}
								<span class="text-sm">{t('bank.confirmRemove')}</span>
								<Button
									variant="destructive"
									disabled={working.has(c.id)}
									onclick={() => remove(c.id)}
								>
									{t('bank.remove')}
								</Button>
								<Button variant="ghost" onclick={() => (confirming = '')}>
									{t('common.cancel')}
								</Button>
							{:else}
								{#if c.errorCode === 'TOKEN_UNREADABLE'}
									<Button disabled={busy || working.has(c.id)} onclick={() => (confirming = c.id)}>
										{t('bank.relink')}
									</Button>
								{:else if c.status === 'login_required'}
									<Button disabled={busy || working.has(c.id)} onclick={() => connect(c.id)}>
										{t('bank.relogin')}
									</Button>
								{:else}
									<Button
										disabled={busy || working.has(c.id) || undecided > 0}
										onclick={() => sync(c.id)}
									>
										{working.has(c.id) ? t('bank.syncing') : t('bank.sync')}
									</Button>
								{/if}
								<Button
									variant="outline"
									href={resolve('/(app)/settings/connections/[connectionId]', {
										connectionId: c.id
									})}
								>
									{t('bank.manageAccounts')}
								</Button>
								<Button variant="outline" onclick={() => (confirming = c.id)}>
									{t('bank.remove')}
								</Button>
							{/if}
						</div>
					</Card.Content>
				</Card.Root>
			</li>
		{/each}
	</ul>
{/if}
