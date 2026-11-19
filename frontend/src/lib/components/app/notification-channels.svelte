<script lang="ts">
	import { onMount } from 'svelte';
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
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';

	type Channel = components['schemas']['NotificationChannel'];
	type Kind = Channel['kind'];
	type Devices = components['schemas']['PushDevices'];

	let channels = $state<Channel[]>([]);
	let devices = $state<Devices>({ available: false, devices: [] });
	let loaded = $state(false);
	let busy = $state(false);
	let error = $state('');

	/** The form: a new channel of a kind (id empty), or the edit of one. */
	type Form = {
		id: string;
		kind: Kind;
		name: string;
		enabled: boolean;
		serverUrl: string;
		target: string;
		secret: string;
		clearSecret: boolean;
		hasSecret: boolean;
		/** The server the channel had when opened for edit (to ask for the token again if it changes). */
		origServer: string;
	};
	let form = $state<Form | null>(null);
	let formError = $state('');
	let confirmDelete = $state('');

	/** The channels and devices; a failed load is shown, never an empty list. */
	async function load() {
		const [c, d] = await Promise.all([
			request(api.GET('/notifications/channels')),
			request(api.GET('/notifications/devices'))
		]);
		if (!c.ok || !d.ok) {
			error = (!c.ok ? c : (d as { message: string })).message;
			return;
		}
		error = '';
		channels = c.data;
		devices = d.data;
		loaded = true;
	}

	/** A readable, translated form of the short reason the last send failed. */
	function reasonText(reason: string): string {
		const http = /^HTTP (\d+)/.exec(reason);
		if (http) return t('notifications.channels.reason.http', { code: http[1] });
		if (reason === 'network') return t('notifications.channels.reason.network');
		if (reason === 'secret unreadable') return t('notifications.channels.reason.secret');
		if (reason === 'url not allowed') return t('notifications.channels.reason.url');
		if (reason.startsWith('relay')) return t('notifications.channels.reason.relay');
		return t('notifications.channels.reason.error');
	}
	onMount(load);

	function add(kind: Kind) {
		formError = '';
		form = {
			id: '',
			kind,
			name: '',
			enabled: true,
			serverUrl: '',
			target: '',
			secret: '',
			clearSecret: false,
			hasSecret: false,
			origServer: ''
		};
	}

	function edit(c: Channel) {
		formError = '';
		form = {
			id: c.id,
			kind: c.kind,
			name: c.name,
			enabled: c.enabled,
			serverUrl: c.serverUrl ?? '',
			target: c.target,
			secret: '',
			clearSecret: false,
			hasSecret: c.hasSecret,
			origServer: c.serverUrl ?? ''
		};
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		const server = form.serverUrl.trim().replace(/\/+$/, '') || 'https://ntfy.sh';
		if (
			form.id &&
			form.kind === 'ntfy' &&
			form.hasSecret &&
			server !== form.origServer &&
			!form.secret &&
			!form.clearSecret
		) {
			formError = t('notifications.channels.tokenAgain');
			return;
		}
		busy = true;
		formError = '';
		const body: components['schemas']['NotificationChannelInput'] = {
			kind: form.kind,
			name: form.name.trim() || undefined,
			enabled: form.enabled,
			target: form.target.trim(),
			locale: i18n.locale
		};
		if (form.kind === 'ntfy') body.serverUrl = form.serverUrl.trim() || undefined;
		// omitted keeps the stored token; "" clears it
		if (form.secret) body.secret = form.secret;
		else if (form.clearSecret) body.secret = '';
		const r = await request<Channel>(
			form.id
				? api.PUT('/notifications/channels/{channelId}', {
						params: { path: { channelId: form.id } },
						body
					})
				: api.POST('/notifications/channels', { body })
		);
		busy = false;
		if (!r.ok) {
			formError = r.message;
			return;
		}
		form = null;
		toast.success(t('notifications.channels.saved'));
		await load();
	}

	async function toggle(c: Channel, enabled: boolean) {
		error = '';
		const body: components['schemas']['NotificationChannelInput'] = {
			kind: c.kind,
			name: c.name,
			enabled,
			target: c.target,
			locale: c.locale
		};
		if (c.serverUrl) body.serverUrl = c.serverUrl;
		const r = await request(
			api.PUT('/notifications/channels/{channelId}', {
				params: { path: { channelId: c.id } },
				body
			})
		);
		if (!r.ok) error = r.message;
		await load();
	}

	async function test(c: Channel) {
		error = '';
		const r = await request(
			api.POST('/notifications/channels/{channelId}/test', {
				params: { path: { channelId: c.id } }
			})
		);
		if (r.ok) toast.success(t('notifications.channels.testSent'));
		else if (r.code === 'channel_failed') toast.error(t('notifications.channels.testFailed'));
		else toast.error(r.message);
		await load(); // shows the channel's last error
	}

	async function remove(c: Channel) {
		if (confirmDelete !== c.id) {
			confirmDelete = c.id;
			return;
		}
		confirmDelete = '';
		const r = await request(
			api.DELETE('/notifications/channels/{channelId}', { params: { path: { channelId: c.id } } })
		);
		if (!r.ok) error = r.message;
		await load();
	}

	async function testDevices() {
		const r = await request(api.POST('/notifications/devices/test'));
		if (r.ok) toast.success(t('notifications.device.testSent', { count: r.data.sent }));
		else toast.error(r.message);
	}

	async function removeDevice(id: string) {
		const r = await request(
			api.DELETE('/notifications/devices/{deviceId}', { params: { path: { deviceId: id } } })
		);
		if (!r.ok) error = r.message;
		await load();
	}
</script>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<h2 class="text-xl font-semibold tracking-tight">{t('notifications.channels.title')}</h2>
		<div class="flex flex-wrap gap-2">
			<Button variant="outline" onclick={() => add('ntfy')}>
				{t('notifications.channels.addNtfy')}
			</Button>
			<Button variant="outline" onclick={() => add('telegram')}>
				{t('notifications.channels.addTelegram')}
			</Button>
		</div>
	</div>
	<p class="-mt-4 text-sm text-muted-foreground">{t('notifications.channels.description')}</p>
	<FormError message={error} />

	{#if form}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Header>
				<Card.Title>
					{t(
						form.kind === 'ntfy' ? 'notifications.channels.ntfy' : 'notifications.channels.telegram'
					)}
				</Card.Title>
			</Card.Header>
			<Card.Content>
				<form class="grid gap-4" onsubmit={submit}>
					<FormError message={formError} />
					<div class="grid gap-2">
						<Label for="ch-name">{t('notifications.channels.field.name')}</Label>
						<Input id="ch-name" maxlength={191} bind:value={form.name} />
					</div>
					{#if form.kind === 'ntfy'}
						<div class="grid gap-2">
							<Label for="ch-server">{t('notifications.channels.field.server')}</Label>
							<Input
								id="ch-server"
								type="url"
								maxlength={2048}
								placeholder="https://ntfy.sh"
								bind:value={form.serverUrl}
							/>
						</div>
						<div class="grid gap-2">
							<Label for="ch-topic">{t('notifications.channels.field.topic')}</Label>
							<Input
								id="ch-topic"
								required
								maxlength={64}
								autocomplete="off"
								bind:value={form.target}
							/>
						</div>
						<div class="grid gap-2">
							<Label for="ch-token">{t('notifications.channels.field.token')}</Label>
							<Input
								id="ch-token"
								type="password"
								autocomplete="off"
								maxlength={512}
								placeholder={form.hasSecret ? t('notifications.channels.secretKept') : ''}
								bind:value={form.secret}
							/>
							{#if form.hasSecret}
								<label class="flex items-center gap-2 text-sm">
									<input
										type="checkbox"
										class="size-4 accent-primary"
										bind:checked={form.clearSecret}
									/>
									{t('notifications.channels.clearToken')}
								</label>
							{/if}
						</div>
					{:else}
						<div class="grid gap-2">
							<Label for="ch-bot">{t('notifications.channels.field.botToken')}</Label>
							<Input
								id="ch-bot"
								type="password"
								required={!form.hasSecret}
								autocomplete="off"
								maxlength={512}
								placeholder={form.hasSecret ? t('notifications.channels.secretKept') : ''}
								bind:value={form.secret}
							/>
						</div>
						<div class="grid gap-2">
							<Label for="ch-chat">{t('notifications.channels.field.chatId')}</Label>
							<Input
								id="ch-chat"
								required
								maxlength={64}
								autocomplete="off"
								bind:value={form.target}
							/>
						</div>
					{/if}
					<label class="flex items-center gap-2 text-sm">
						<input type="checkbox" class="size-4 accent-primary" bind:checked={form.enabled} />
						{t('notifications.channels.field.enabled')}
					</label>
					<div class="flex gap-2">
						<Button type="submit" disabled={busy}>{t('common.save')}</Button>
						<Button type="button" variant="outline" onclick={() => (form = null)}>
							{t('common.cancel')}
						</Button>
					</div>
				</form>
			</Card.Content>
		</Card.Root>
	{/if}

	{#if loaded && channels.length === 0 && !form}
		<p class="text-sm text-muted-foreground">{t('notifications.channels.empty')}</p>
	{/if}

	{#each channels as c (c.id)}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Header>
				<Card.Title class="flex flex-wrap items-center gap-2">
					{c.name}
					<Badge variant="secondary">
						{t(
							c.kind === 'ntfy' ? 'notifications.channels.ntfy' : 'notifications.channels.telegram'
						)}
					</Badge>
					{#if !c.enabled}
						<Badge variant="outline">{t('notifications.channels.off')}</Badge>
					{/if}
				</Card.Title>
				<Card.Description class="break-all">
					{c.kind === 'ntfy' ? `${c.serverUrl}/${c.target}` : c.target}
				</Card.Description>
			</Card.Header>
			<Card.Content class="flex flex-col gap-3">
				{#if c.lastError}
					<p class="text-sm text-destructive">
						{t('notifications.channels.lastError', { reason: reasonText(c.lastError) })}
					</p>
				{:else if c.lastSuccessAt}
					<p class="text-sm text-muted-foreground">
						{t('notifications.channels.lastSuccess', {
							date: formatDate(c.lastSuccessAt.slice(0, 10))
						})}
					</p>
				{/if}
				<div class="flex flex-wrap gap-2">
					<Button onclick={() => test(c)}>{t('notifications.channels.test')}</Button>
					<Button variant="outline" onclick={() => toggle(c, !c.enabled)}>
						{t(c.enabled ? 'notifications.channels.disable' : 'notifications.channels.enable')}
					</Button>
					<Button variant="outline" onclick={() => edit(c)}>
						{t('notifications.channels.edit')}
					</Button>
					<Button variant="destructive" onclick={() => remove(c)}>
						{confirmDelete === c.id
							? t('notifications.channels.confirmDelete')
							: t('notifications.channels.delete')}
					</Button>
				</div>
			</Card.Content>
		</Card.Root>
	{/each}

	{#if devices.available}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Header>
				<Card.Title>{t('notifications.relay.title')}</Card.Title>
				<Card.Description>{t('notifications.relay.description')}</Card.Description>
			</Card.Header>
			<Card.Content class="flex flex-col gap-3">
				{#if devices.devices.length === 0}
					<p class="text-sm text-muted-foreground">{t('notifications.relay.empty')}</p>
				{:else}
					<ul class="flex flex-col gap-2">
						{#each devices.devices as d (d.id)}
							<li class="flex items-center justify-between gap-2 text-sm">
								<span>
									{t(
										d.platform === 'ios' ? 'notifications.relay.ios' : 'notifications.relay.android'
									)}
									· {formatDate(d.createdAt.slice(0, 10))}
								</span>
								<Button variant="outline" size="sm" onclick={() => removeDevice(d.id)}>
									{t('notifications.channels.delete')}
								</Button>
							</li>
						{/each}
					</ul>
					<div>
						<Button onclick={testDevices}>{t('notifications.channels.test')}</Button>
					</div>
				{/if}
			</Card.Content>
		</Card.Root>
	{/if}
</div>
