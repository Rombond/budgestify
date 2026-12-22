<script lang="ts">
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import RoomConfirm from '#lib/components/app/room-confirm.svelte';
	import RoomCard from '#lib/components/app/room-card.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import type { components } from '#lib/api/schema.js';

	type RoomStatus = components['schemas']['RoomStatus'];

	let year = $state(new Date().getFullYear());
	let rooms = $state<RoomStatus[] | null>(null);
	let error = $state('');
	// bumped when a contribution is confirmed: the figures are read again
	let version = $state(0);
	// the limit's currency before one is typed: the Household's, else CAD (the server's own default)
	const defaultCurrency = $derived(households.list[0]?.referenceCurrency ?? 'CAD');

	$effect(() => {
		const y = year;
		void version;
		let stale = false;
		rooms = null;
		error = '';
		void request(api.GET('/contribution-room', { params: { query: { year: y } } })).then((res) => {
			if (stale) return;
			if (res.ok) rooms = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});

	function saved(s: RoomStatus) {
		// an answer for a year the User has left is not for this list
		if (s.year !== year) return;
		rooms = (rooms ?? []).map((r) => (r.subtype === s.subtype ? s : r));
	}
</script>

<svelte:head>
	<title>{pageTitle(t('room.title'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-center justify-between gap-3">
	<h1 class="text-3xl font-semibold tracking-tight">{t('room.title')}</h1>
	<div class="flex items-center gap-1">
		<Button
			variant="outline"
			size="sm"
			aria-label={t('room.previous')}
			disabled={year <= 1900}
			onclick={() => (year -= 1)}
		>
			←
		</Button>
		<span class="w-16 text-center font-medium tabular-nums" aria-live="polite">{year}</span>
		<Button
			variant="outline"
			size="sm"
			aria-label={t('room.next')}
			disabled={year >= 2200}
			onclick={() => (year += 1)}
		>
			→
		</Button>
	</div>
</header>

<FormError message={error} />
{#if rooms === null && !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{:else if rooms}
	<div class="grid items-start gap-4 lg:grid-cols-2 2xl:grid-cols-3">
		{#each rooms as status (`${status.year}-${status.subtype}`)}
			<div class="flex flex-col gap-4">
				<RoomCard {status} {defaultCurrency} onsaved={saved} />
				<RoomConfirm {status} onconfirmed={() => version++} />
			</div>
		{/each}
		<p class="col-span-full text-xs text-muted-foreground">{t('room.hint')}</p>
	</div>
{/if}
