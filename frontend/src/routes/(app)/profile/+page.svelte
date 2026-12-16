<script lang="ts">
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { i18n, LOCALES, pageTitle, supported, t } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { request } from '#lib/ledger/request.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { allZones, browserZone } from '#lib/zone.js';
	import { session } from '#lib/session.svelte.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();

	const user = $derived(session.user ?? data.user);
	// the form starts from the User once
	// svelte-ignore state_referenced_locally
	let form = $state({
		displayName: data.user.displayName,
		locale: i18n.locale,
		currency: data.user.currency ?? '',
		timezone: data.user.timezone ?? ''
	});
	let error = $state('');
	let busy = $state(false);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const currency = form.currency.trim().toUpperCase();
		if (currency && !/^[A-Z]{3}$/.test(currency)) {
			error = t('accounts.error.currency');
			return;
		}
		busy = true;
		const tag = LOCALES.find((l) => l.code === supported(form.locale))?.tag ?? 'en-US';
		const res = await request(
			api.PUT('/me', {
				body: {
					displayName: form.displayName.trim(),
					locale: tag,
					...(currency ? { currency } : {}),
					...(form.timezone ? { timezone: form.timezone } : {})
				}
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		session.user = res.data;
		i18n.set(form.locale);
		households.applyZone();
		toast.success(t('page.profile.saved'));
	}
</script>

<svelte:head>
	<title>{pageTitle(t('shell.profile'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('shell.profile')}</h1>
<Card.Root class="rounded-2xl border-none shadow-sm">
	<Card.Content class="flex flex-col gap-1">
		<p class="text-xl font-semibold">{user.displayName}</p>
		<p class="text-muted-foreground">{user.login}</p>
		<Badge variant="secondary" class="mt-3">
			{user.isAdmin ? t('page.profile.admin') : t('page.profile.user')}
		</Badge>
		<form class="mt-6 flex flex-col gap-4" onsubmit={save}>
			<FormError message={error} />
			<div class="grid gap-2">
				<Label for="pf-name">{t('auth.field.displayName')}</Label>
				<Input
					id="pf-name"
					required
					maxlength={100}
					autocomplete="name"
					bind:value={form.displayName}
				/>
			</div>
			<div class="grid gap-2">
				<Label for="pf-lang">{t('page.profile.language')}</Label>
				<select id="pf-lang" class={SELECT_CLASS} bind:value={form.locale}>
					{#each LOCALES as l (l.code)}<option value={l.code}>{l.name}</option>{/each}
				</select>
			</div>
			<div class="grid gap-4 sm:grid-cols-2">
				<div class="grid gap-2">
					<Label for="pf-currency">{t('page.profile.currency')}</Label>
					<Input
						id="pf-currency"
						maxlength={3}
						class="uppercase"
						placeholder={t('page.profile.default')}
						bind:value={form.currency}
					/>
				</div>
				<div class="grid gap-2">
					<Label for="pf-zone">{t('households.timezone.title')}</Label>
					<select id="pf-zone" class={SELECT_CLASS} bind:value={form.timezone}>
						<option value="">{t('page.profile.default')}</option>
						{#each allZones(form.timezone || browserZone()) as z (z)}
							<option value={z}>{z}</option>
						{/each}
					</select>
				</div>
			</div>
			<p class="-mt-2 text-xs text-muted-foreground">{t('page.profile.personalHint')}</p>
			<Button type="submit" class="self-start" disabled={busy}>{t('common.save')}</Button>
		</form>
	</Card.Content>
</Card.Root>
