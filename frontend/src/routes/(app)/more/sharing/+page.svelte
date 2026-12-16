<script lang="ts">
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import SharingHistory from '#lib/components/app/sharing-history.svelte';
	import SplitRuleForm from '#lib/components/app/split-rule-form.svelte';
	import { splitRuleText } from '#lib/components/app/split-rule-text.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatDate } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { loadMembers, today, type Member } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import { loadGuests, type Guest } from '#lib/sharing/data.js';
	import { ruleVersions, versionStatus, type AuditEntry } from '#lib/sharing/history.js';
	import type { Participant, SplitKind, SplitRule } from '#lib/sharing/split.js';
	import { session } from '#lib/session.svelte.js';

	const KINDS: SplitKind[] = ['equal', 'income_proportional', 'fixed_shares'];
	const decimal = decimalSeparator();

	let members = $state<Member[]>([]);
	let guests = $state<Guest[]>([]);
	let rule = $state<SplitRule | null>(null);
	let entries = $state<AuditEntry[]>([]);
	let loaded = $state(false);
	let loadError = $state('');
	let ruleError = $state('');
	let guestError = $state('');
	let busy = $state(false);
	let editing = $state(false);
	let newGuest = $state('');
	let guestFrom = $state('');
	/** The Guest whose removal is being confirmed. */
	let removing = $state('');
	let version = $state(0);

	const household = $derived(households.selected);
	const trip = $derived(household?.kind === 'trip');
	const isAdmin = $derived(
		members.some((m) => m.userId === session.user?.id && m.role === 'admin')
	);
	const participants = $derived<Participant[]>([
		...members.map((m) => ({ id: m.userId, name: m.displayName, guest: false })),
		...guests.map((g) => ({ id: g.id, name: g.name, guest: true }))
	]);
	const names = $derived(new Map(participants.map((p) => [p.id, p.name])));
	const nameOf = (id: string) => names.get(id) ?? t('split.former');
	const versions = $derived(ruleVersions(entries));
	// the version in force today: the latest one that has started
	const status = $derived(versionStatus(versions, today()));

	async function load(id: string, isStale: () => boolean) {
		const [mem, gst, rl, hist] = await Promise.all([
			loadMembers(id),
			loadGuests(id),
			request(
				api.GET('/households/{householdId}/split-rule', { params: { path: { householdId: id } } })
			),
			request(
				api.GET('/households/{householdId}/sharing-history', {
					params: { path: { householdId: id } }
				})
			)
		]);
		if (isStale()) return;
		const failed = [mem, rl, hist].find((r) => !r.ok);
		loadError = failed && !failed.ok ? failed.message : '';
		if (mem.ok) members = mem.data;
		guests = gst.ok ? gst.data : [];
		if (rl.ok) rule = rl.data;
		if (hist.ok) entries = hist.data;
		loaded = true;
	}

	// bumped by every load, so an older answer never overwrites a newer one
	let generation = 0;

	$effect(() => {
		if (!households.loaded) return;
		const id = household?.id;
		members = [];
		guests = [];
		rule = null;
		entries = [];
		loaded = false;
		loadError = '';
		editing = false;
		removing = '';
		if (!id) return;
		const g = ++generation;
		void load(id, () => g !== generation);
		return () => {
			generation++;
		};
	});

	function reload() {
		if (!household) return Promise.resolve();
		const g = ++generation;
		return load(household.id, () => g !== generation);
	}

	async function saveRule(next: SplitRule, effectiveFrom?: string) {
		if (!household) return;
		busy = true;
		ruleError = '';
		const res = await request(
			api.PUT('/households/{householdId}/split-rule', {
				params: { path: { householdId: household.id }, query: { effectiveFrom } },
				body: next
			})
		);
		busy = false;
		if (!res.ok) {
			ruleError = res.message;
			return;
		}
		toast.success(t('split.saved'));
		editing = false;
		version++;
		await reload();
	}

	async function addGuest(e: SubmitEvent) {
		e.preventDefault();
		if (!household) return;
		busy = true;
		guestError = '';
		const res = await request(
			api.POST('/households/{householdId}/guests', {
				params: { path: { householdId: household.id } },
				body: { name: newGuest.trim(), from: guestFrom || undefined }
			})
		);
		busy = false;
		if (!res.ok) {
			guestError = res.message;
			return;
		}
		toast.success(t('guests.added'));
		newGuest = '';
		guestFrom = '';
		await reload();
	}

	async function removeGuest(guestId: string) {
		if (!household) return;
		busy = true;
		guestError = '';
		const res = await request(
			api.DELETE('/households/{householdId}/guests/{guestId}', {
				params: { path: { householdId: household.id, guestId } }
			})
		);
		busy = false;
		removing = '';
		if (!res.ok) {
			guestError = res.message;
			return;
		}
		toast.success(t('guests.removed'));
		await reload();
	}
</script>

<svelte:head>
	<title>{pageTitle(t('sharing.title'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('sharing.title')}</h1>

{#if !households.loaded}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{:else if !household}
	<p class="text-sm text-muted-foreground">
		{t('sharing.noHousehold')}
		<a
			class="text-primary underline-offset-4 hover:underline"
			href={resolve('/(app)/more/households')}
		>
			{t('households.title')}
		</a>
	</p>
{:else}
	<p class="mb-6 text-sm text-muted-foreground">
		{household.name}
		{#if trip}<Badge variant="secondary" class="ml-1">{t('households.kind.trip')}</Badge>{/if}
		·
		<a
			class="text-primary underline-offset-4 hover:underline"
			href={resolve('/(app)/more/balances')}
		>
			{t('balances.title')}
		</a>
	</p>
	<FormError message={loadError} />

	{#if !loaded}
		<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
	{:else}
		<div class="flex flex-col gap-8">
			<section class="space-y-3">
				<h2 class="px-1 text-lg font-semibold">{t('split.default.title')}</h2>
				<Card.Root class="rounded-2xl border-none shadow-sm">
					<Card.Content class="flex flex-col gap-4">
						<p class="text-sm">
							{rule ? splitRuleText(rule, nameOf, decimal) : t('split.followsDefault')}
						</p>
						{#if isAdmin}
							{#if editing}
								{#key version}
									<SplitRuleForm
										{participants}
										{rule}
										kinds={KINDS}
										allowSubset={false}
										withDate
										submitLabel={t('common.save')}
										{busy}
										error={ruleError}
										onsubmit={saveRule}
									/>
								{/key}
								<Button variant="ghost" onclick={() => (editing = false)}>
									{t('common.cancel')}
								</Button>
							{:else}
								<div>
									<Button variant="outline" onclick={() => (editing = true)}>
										{t('split.change')}
									</Button>
								</div>
							{/if}
						{:else}
							<p class="text-sm text-muted-foreground">{t('split.default.adminsOnly')}</p>
						{/if}
					</Card.Content>
				</Card.Root>

				<h3 class="mt-2 px-1 text-base font-semibold">
					{t('split.versions.title')}
				</h3>
				<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
					{#each versions as v (v.id)}
						<div class="flex flex-wrap items-center gap-2 px-5 py-3 text-sm">
							<span class="font-medium">
								{t('split.versions.from', { date: formatDate(`${v.effectiveFrom}T00:00:00`) })}
							</span>
							{#if v.id === status.current}<Badge>{t('split.versions.current')}</Badge>{/if}
							{#if status.upcoming.has(v.id)}<Badge variant="outline">
									{t('split.versions.upcoming')}
								</Badge>{/if}
							<span class="min-w-0 flex-1 break-words text-muted-foreground">
								{v.rule ? splitRuleText(v.rule, nameOf, decimal) : '—'}
							</span>
						</div>
					{/each}
					<p class="px-5 py-3 text-sm text-muted-foreground">{t('split.versions.initial')}</p>
				</Card.Root>
			</section>

			{#if trip}
				<section class="space-y-3">
					<h2 class="px-1 text-lg font-semibold">{t('guests.title')}</h2>
					<FormError message={guestError} />
					{#if guests.length === 0}
						<p class="px-1 text-sm text-muted-foreground">{t('guests.empty')}</p>
					{:else}
						<Card.Root
							class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm"
						>
							{#each guests as g (g.id)}
								<div class="flex flex-wrap items-center gap-3 px-5 py-3">
									<span class="flex-1 font-medium">{g.name}</span>
									{#if isAdmin}
										{#if removing === g.id}
											<span class="text-sm">{t('guests.confirmRemove')}</span>
											<Button
												size="sm"
												variant="destructive"
												disabled={busy}
												onclick={() => removeGuest(g.id)}
											>
												{t('guests.remove')}
											</Button>
											<Button size="sm" variant="ghost" onclick={() => (removing = '')}>
												{t('common.cancel')}
											</Button>
										{:else}
											<Button
												size="sm"
												variant="ghost"
												aria-label={t('guests.removeLabel', { name: g.name })}
												onclick={() => (removing = g.id)}
											>
												{t('guests.remove')}
											</Button>
										{/if}
									{/if}
								</div>
							{/each}
						</Card.Root>
					{/if}
					{#if isAdmin}
						<Card.Root class="rounded-2xl border-none shadow-sm">
							<Card.Content>
								<form class="flex flex-col gap-4" onsubmit={addGuest}>
									<div class="grid gap-2">
										<Label for="guest-name">{t('guests.field.name')}</Label>
										<Input
											id="guest-name"
											required
											maxlength={100}
											autocomplete="off"
											bind:value={newGuest}
										/>
										<p class="text-sm text-muted-foreground">{t('guests.hint')}</p>
									</div>
									<div class="grid gap-2">
										<Label for="guest-from">{t('guests.field.from')}</Label>
										<Input id="guest-from" type="date" class="max-w-48" bind:value={guestFrom} />
										<p class="text-sm text-muted-foreground">{t('guests.fromHint')}</p>
									</div>
									<Button type="submit" disabled={busy}>{t('guests.add')}</Button>
								</form>
							</Card.Content>
						</Card.Root>
					{/if}
				</section>
			{/if}

			<section class="space-y-3">
				<h2 class="px-1 text-lg font-semibold">{t('sharing.history.title')}</h2>
				<SharingHistory {entries} {names} />
			</section>
		</div>
	{/if}
{/if}
