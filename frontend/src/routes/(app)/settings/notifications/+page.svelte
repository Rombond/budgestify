<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import NotificationChannels from '#lib/components/app/notification-channels.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { i18n, pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, session } from '#lib/session.svelte.js';
	import {
		deviceSubscription,
		keyBytes,
		markEnabled,
		pushSupported,
		sameKey,
		sendSubscription,
		unsubscribeDevice
	} from '#lib/push.js';

	type Prefs = components['schemas']['NotificationPreferences'];
	type Household = components['schemas']['Household'];

	const supported = pushSupported;

	let permission = $state<NotificationPermission>(supported ? Notification.permission : 'default');
	let subscribed = $state(false);
	let busy = $state(false);
	let error = $state('');
	let prefs = $state<Prefs | null>(null);
	let households = $state<Household[]>([]);

	async function send(sub: PushSubscription, refreshOnly: boolean) {
		const r = await sendSubscription(sub, i18n.locale, refreshOnly);
		if (!r.ok) throw new Error(errorMessage(r.code, r.response));
	}

	onMount(async () => {
		const [p, h] = await Promise.all([
			api.GET('/notifications/preferences'),
			api.GET('/households')
		]);
		prefs = p.data ?? null;
		households = h.data ?? [];
		if (!supported || permission !== 'granted') return;
		try {
			const sub = await deviceSubscription();
			if (!sub) return;
			// only refresh a subscription this User already has: never take over another User's
			await send(sub, true);
			subscribed = true;
		} catch {
			/* not ours (or offline): the device shows as off until enabled */
		}
	});

	async function enable() {
		busy = true;
		error = '';
		try {
			permission = await Notification.requestPermission();
			if (permission !== 'granted') return;
			const { data } = await api.GET('/notifications/vapid-public-key');
			if (!data) throw new Error(t('error.network'));
			const reg = await navigator.serviceWorker.ready;
			let sub = await reg.pushManager.getSubscription();
			// made with another server key (keys rotated): start over
			if (sub && !sameKey(sub, data.publicKey)) {
				await sub.unsubscribe();
				sub = null;
			}
			sub ??= await reg.pushManager.subscribe({
				userVisibleOnly: true,
				applicationServerKey: keyBytes(data.publicKey)
			});
			await send(sub, false);
			if (session.user) markEnabled(session.user.id, sub.endpoint);
			subscribed = true;
		} catch (e) {
			error = e instanceof Error ? e.message : t('error.network');
		} finally {
			busy = false;
		}
	}

	async function disable() {
		busy = true;
		error = '';
		await unsubscribeDevice();
		subscribed = false;
		busy = false;
	}

	async function test() {
		const { data, error: err, response } = await api.POST('/notifications/test');
		if (data) toast.success(t('notifications.device.testSent', { count: data.sent }));
		else toast.error(errorMessage(err?.code, response));
	}

	async function save(next: Prefs) {
		const {
			data,
			error: err,
			response
		} = await api.PUT('/notifications/preferences', {
			body: next
		});
		if (data) {
			prefs = data;
			toast.success(t('notifications.prefs.saved'));
		} else toast.error(errorMessage(err?.code, response));
	}

	function toggle(
		field: 'dueItems' | 'capOver' | 'coherence' | 'connections' | 'capNear',
		on: boolean
	) {
		if (prefs) save({ ...prefs, [field]: on });
	}

	function toggleHousehold(id: string, on: boolean) {
		if (!prefs) return;
		const muted = prefs.mutedHouseholdIds.filter((h) => h !== id);
		save({ ...prefs, mutedHouseholdIds: on ? muted : [...muted, id] });
	}
</script>

<svelte:head>
	<title>{pageTitle(t('notifications.title'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('notifications.title')}</h1>
<div class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-2 2xl:grid-cols-3">
	<Card.Root class="rounded-2xl border-none shadow-sm">
		<Card.Header>
			<Card.Title>{t('notifications.device.title')}</Card.Title>
			<Card.Description>{t('notifications.device.description')}</Card.Description>
		</Card.Header>
		<Card.Content class="flex flex-col items-start gap-4">
			<FormError message={error} />
			{#if !supported}
				<p class="text-sm text-muted-foreground">
					{t(
						isSecureContext ? 'notifications.device.unsupported' : 'notifications.device.insecure'
					)}
				</p>
			{:else if permission === 'denied'}
				<p class="text-sm text-muted-foreground">{t('notifications.device.denied')}</p>
			{:else if subscribed}
				<p class="text-sm">{t('notifications.device.on')}</p>
				<div class="flex flex-wrap gap-2">
					<Button onclick={test} disabled={busy}>{t('notifications.device.test')}</Button>
					<Button variant="outline" onclick={disable} disabled={busy}>
						{t('notifications.device.disable')}
					</Button>
				</div>
			{:else}
				<Button onclick={enable} disabled={busy}>{t('notifications.device.enable')}</Button>
			{/if}
		</Card.Content>
	</Card.Root>

	{#if prefs}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Header>
				<Card.Title>{t('notifications.prefs.title')}</Card.Title>
			</Card.Header>
			<Card.Content class="flex flex-col gap-3">
				{#each [['dueItems', t('notifications.prefs.dueItems')], ['capNear', t('notifications.prefs.capNear')], ['capOver', t('notifications.prefs.capOver')], ['coherence', t('notifications.prefs.coherence')], ['connections', t('notifications.prefs.connections')]] as const as [field, label] (field)}
					<label class="flex items-center gap-3">
						<input
							type="checkbox"
							class="size-4 accent-primary"
							checked={prefs[field]}
							onchange={(e) => toggle(field, e.currentTarget.checked)}
						/>
						<span>{label}</span>
					</label>
				{/each}
				{#if households.length > 0}
					<h3 class="mt-3 text-sm font-medium text-muted-foreground">
						{t('notifications.prefs.households')}
					</h3>
					{#each households as h (h.id)}
						<label class="flex items-center gap-3">
							<input
								type="checkbox"
								class="size-4 accent-primary"
								checked={!prefs.mutedHouseholdIds.includes(h.id)}
								onchange={(e) => toggleHousehold(h.id, e.currentTarget.checked)}
							/>
							<span>{h.name}</span>
						</label>
					{/each}
				{/if}
			</Card.Content>
		</Card.Root>
	{/if}

	<NotificationChannels />
</div>
