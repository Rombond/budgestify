<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import TripFrom from '#lib/components/app/trip-from.svelte';
	import FxRates from '#lib/components/app/fx-rates.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { resolve } from '$app/paths';
	import { formatDate } from '#lib/i18n/format.js';
	import { i18n, pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { regionCurrency } from '#lib/i18n/region.js';
	import { loadMembers, SELECT_CLASS, type Member } from '#lib/ledger/data.js';
	import { households, type Household } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import { allZones, browserZone } from '#lib/zone.js';
	import { session } from '#lib/session.svelte.js';

	type HouseholdInvitation = components['schemas']['HouseholdInvitation'];
	type SentInvitation = components['schemas']['SentHouseholdInvitation'];
	type Role = components['schemas']['Role'];
	type HouseholdKind = components['schemas']['HouseholdKind'];

	let invitations = $state<HouseholdInvitation[] | null>(null);
	let listError = $state('');
	let members = $state<Member[]>([]);
	let sent = $state<SentInvitation[]>([]);
	let invite = $state({ login: '', role: 'member' as Role, from: '' });
	let inviteError = $state('');
	let create = $state({
		name: '',
		referenceCurrency: regionCurrency(i18n.tag),
		kind: 'home' as HouseholdKind
	});
	let createError = $state('');
	let inviting = $state(false);
	let creating = $state(false);
	/** The Member whose removal or departure is being confirmed, and the last error of one. */
	let leaving = $state('');
	let leaveError = $state('');
	let leaveBusy = $state(false);
	/** The role picked in a select but not saved yet, and the Member whose own lowering is being confirmed. */
	let roleDraft = $state<Record<string, Role>>({});
	let confirmRole = $state('');
	let roleBusy = $state(false);
	/** Ids of the invitations being answered. */
	let answering = $state<string[]>([]);
	/** Ids of the archived Households the caller administers, so only they see "Bring back" (#146). */
	let archivedAdmins = $state<Set<string>>(new Set());

	const household = $derived(households.selected);
	const isAdmin = $derived(
		members.some((m) => m.userId === session.user?.id && m.role === 'admin')
	);

	async function loadInvitations() {
		const res = await request(api.GET('/me/household-invitations'));
		if (res.ok) invitations = res.data;
		else listError = res.message;
	}
	void loadInvitations();

	async function loadSent(householdId: string) {
		const res = await request(
			api.GET('/households/{householdId}/invitations', { params: { path: { householdId } } })
		);
		return res.ok ? res.data : [];
	}

	// the admins' list of invitations sent
	$effect(() => {
		const id = household?.id;
		sent = [];
		if (!id || !isAdmin) return;
		let stale = false;
		void loadSent(id).then((list) => {
			if (!stale) sent = list;
		});
		return () => {
			stale = true;
		};
	});

	$effect(() => {
		const id = household?.id;
		members = [];
		// a Household switch drops the pending role picks: they belonged to the former one
		roleDraft = {};
		confirmRole = '';
		if (!id) return;
		let stale = false;
		void loadMembers(id).then((res) => {
			if (!stale && res.ok) members = res.data;
		});
		return () => {
			stale = true;
		};
	});

	// the caller's role in each archived Household: only its admin can bring it back (#146)
	$effect(() => {
		const homes = households.archived;
		archivedAdmins = new Set();
		if (homes.length === 0) return;
		let stale = false;
		void Promise.all(
			homes.map(async (h) => {
				const res = await loadMembers(h.id);
				return res.ok && res.data.some((m) => m.userId === session.user?.id && m.role === 'admin')
					? h.id
					: null;
			})
		).then((ids) => {
			if (!stale) archivedAdmins = new Set(ids.filter((id): id is string => id !== null));
		});
		return () => {
			stale = true;
		};
	});

	async function answer(inv: HouseholdInvitation, accept: boolean) {
		listError = '';
		answering = [...answering, inv.id];
		const path = { params: { path: { invitationId: inv.id } } };
		const res = await request(
			accept
				? api.POST('/me/household-invitations/{invitationId}/accept', path)
				: api.POST('/me/household-invitations/{invitationId}/decline', path)
		);
		answering = answering.filter((id) => id !== inv.id);
		if (!res.ok) {
			listError = res.message;
			return;
		}
		toast.success(
			accept ? t('households.accepted', { household: inv.householdName }) : t('households.declined')
		);
		await loadInvitations();
		if (accept) await households.load();
	}

	async function sendInvite(e: SubmitEvent) {
		e.preventDefault();
		if (!household) return;
		inviteError = '';
		inviting = true;
		const res = await request(
			api.POST('/households/{householdId}/invitations', {
				params: { path: { householdId: household.id } },
				body: {
					login: invite.login.trim(),
					role: invite.role,
					from: (household.kind === 'trip' && invite.from) || undefined
				}
			})
		);
		inviting = false;
		if (!res.ok) {
			inviteError = res.message;
			return;
		}
		// the answer is the same whether the login exists or not
		toast.success(t('households.invite.sent'));
		invite.login = '';
		invite.from = '';
		sent = await loadSent(household.id);
	}

	/** A Member leaves (their own id), or an admin removes them. The server refuses while balances or rules hold them (409). */
	async function leave(m: Member) {
		if (!household) return;
		const self = m.userId === session.user?.id;
		if (leaveBusy) return;
		leaveError = '';
		leaveBusy = true;
		const res = await request(
			api.DELETE('/households/{householdId}/members/{userId}', {
				params: { path: { householdId: household.id, userId: m.userId } }
			})
		);
		leaving = '';
		leaveBusy = false;
		if (!res.ok) {
			leaveError = res.message;
			return;
		}
		toast.success(self ? t('households.left') : t('households.removed', { name: m.displayName }));
		if (self) {
			await households.load();
		} else {
			const next = await loadMembers(household.id);
			if (next.ok) members = next.data;
		}
	}

	// the settings of the picked Household start from it again when it changes
	let settings = $derived({
		name: household?.name ?? '',
		currency: household?.referenceCurrency ?? '',
		timezone: household?.timezone ?? ''
	});
	let settingsError = $state('');
	let saving = $state(false);
	let deleting = $state(false);

	/** Saves the Household with some of its settings changed. */
	async function put(h: Household, change: { archived?: boolean } = {}, from = settings) {
		const currency = from.currency.trim().toUpperCase();
		if (!/^[A-Z]{3}$/.test(currency)) {
			settingsError = t('accounts.error.currency');
			return;
		}
		settingsError = '';
		saving = true;
		const res = await request(
			api.PUT('/households/{householdId}', {
				params: { path: { householdId: h.id } },
				body: {
					name: from.name.trim(),
					referenceCurrency: currency,
					timezone: from.timezone,
					...change
				}
			})
		);
		saving = false;
		if (!res.ok) {
			settingsError = res.message;
			return;
		}
		toast.success(t('households.settings.saved'));
		await households.load();
	}

	const restore = (h: Household) =>
		put(
			h,
			{ archived: false },
			{ name: h.name, currency: h.referenceCurrency, timezone: h.timezone }
		);

	async function remove(h: Household) {
		settingsError = '';
		saving = true;
		const res = await request(
			api.DELETE('/households/{householdId}', { params: { path: { householdId: h.id } } })
		);
		saving = false;
		deleting = false;
		if (!res.ok) {
			settingsError = res.status === 409 ? t('households.delete.used') : res.message;
			return;
		}
		toast.success(t('households.deleted'));
		await households.load();
	}

	/** Saves the role picked for a Member; an admin lowering their own role is asked twice. */
	function pressRole(m: Member) {
		const role = roleDraft[m.userId] ?? m.role;
		if (!household || role === m.role) return;
		// alone they cannot take admin back, so a self-lowering asks again
		if (m.userId === session.user?.id && m.role === 'admin') confirmRole = m.userId;
		else void applyRole(m);
	}

	async function applyRole(m: Member) {
		const role = roleDraft[m.userId] ?? m.role;
		if (!household || role === m.role) return;
		roleBusy = true;
		await setRole(m, role);
		roleBusy = false;
		confirmRole = '';
	}

	async function setRole(m: Member, role: Role) {
		if (!household || role === m.role) return;
		leaveError = '';
		const res = await request(
			api.PUT('/households/{householdId}/members/{userId}', {
				params: { path: { householdId: household.id, userId: m.userId } },
				body: { role }
			})
		);
		if (!res.ok) leaveError = res.status === 409 ? t('households.role.lastAdmin') : res.message;
		const next = await loadMembers(household.id);
		if (next.ok) members = next.data;
	}

	async function revoke(invitationId: string) {
		if (!household) return;
		const res = await request(
			api.DELETE('/households/{householdId}/invitations/{invitationId}', {
				params: { path: { householdId: household.id, invitationId } }
			})
		);
		if (!res.ok) {
			inviteError = res.message;
			return;
		}
		toast.success(t('households.sent.revoked'));
		sent = await loadSent(household.id);
	}

	async function createHousehold(e: SubmitEvent) {
		e.preventDefault();
		createError = '';
		const currency = create.referenceCurrency.trim().toUpperCase();
		if (!/^[A-Z]{3}$/.test(currency)) {
			createError = t('accounts.error.currency');
			return;
		}
		creating = true;
		const res = await request(
			api.POST('/households', {
				body: {
					name: create.name.trim(),
					referenceCurrency: currency,
					kind: create.kind,
					timezone: browserZone()
				}
			})
		);
		creating = false;
		if (!res.ok) {
			createError = res.message;
			return;
		}
		toast.success(t('households.created'));
		create.name = '';
		await households.load();
		households.select(res.data.id);
	}
</script>

<svelte:head>
	<title>{pageTitle(t('households.title'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('households.title')}</h1>

<div
	class="flex flex-col gap-8 xl:block xl:columns-2 xl:gap-6 xl:[&>*]:mb-8 xl:[&>*]:break-inside-avoid"
>
	<section class="space-y-2">
		<h2 class="px-1 text-lg font-semibold">
			{t('households.invitations.title')}
		</h2>
		<FormError message={listError} />
		{#if invitations === null}
			{#if !listError}<p class="text-sm text-muted-foreground" aria-live="polite">
					{t('common.loading')}
				</p>{/if}
		{:else if invitations.length === 0}
			<p class="px-1 text-sm text-muted-foreground">{t('households.invitations.empty')}</p>
		{:else}
			<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
				{#each invitations as inv (inv.id)}
					<div class="flex flex-wrap items-center gap-3 px-5 py-4">
						<div class="flex min-w-0 flex-1 flex-col gap-1">
							<span class="font-medium">{inv.householdName}</span>
							<span class="text-sm text-muted-foreground">
								{t('households.invitations.from', {
									name: inv.invitedByName,
									date: formatDate(inv.createdAt)
								})}
							</span>
						</div>
						<Badge variant="secondary">{t(`households.role.${inv.role}`)}</Badge>
						<Button
							size="sm"
							disabled={answering.includes(inv.id)}
							aria-label={t('households.invitations.acceptLabel', { household: inv.householdName })}
							onclick={() => answer(inv, true)}
						>
							{t('households.invitations.accept')}
						</Button>
						<Button
							size="sm"
							variant="ghost"
							disabled={answering.includes(inv.id)}
							aria-label={t('households.invitations.declineLabel', {
								household: inv.householdName
							})}
							onclick={() => answer(inv, false)}
						>
							{t('households.invitations.decline')}
						</Button>
					</div>
				{/each}
			</Card.Root>
		{/if}
	</section>

	{#if household}
		<section class="space-y-2">
			<h2 class="px-1 text-lg font-semibold">
				{t('households.members', { household: household.name })}
			</h2>
			<p class="px-1 text-sm text-muted-foreground">
				{#if household.kind === 'trip'}<Badge variant="secondary" class="mr-1">
						{t('households.kind.trip')}
					</Badge>{/if}
				<a
					class="text-primary underline-offset-4 hover:underline"
					href={resolve('/(app)/more/balances')}
				>
					{t('balances.title')}
				</a>
				·
				<a
					class="text-primary underline-offset-4 hover:underline"
					href={resolve('/(app)/more/sharing')}
				>
					{t('sharing.title')}
				</a>
			</p>
			<FormError message={leaveError} />
			<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
				{#each members as m (m.userId)}
					{@const self = m.userId === session.user?.id}
					<div class="flex flex-wrap items-center gap-3 px-5 py-3">
						<span class="flex-1 font-medium">{m.displayName}</span>
						{#if isAdmin}
							{@const draft = roleDraft[m.userId] ?? m.role}
							<select
								class="{SELECT_CLASS} w-auto"
								aria-label={t('households.role.of', { name: m.displayName })}
								value={draft}
								onchange={(e) => (roleDraft[m.userId] = e.currentTarget.value as Role)}
							>
								<option value="member">{t('households.role.member')}</option>
								<option value="admin">{t('households.role.admin')}</option>
							</select>
							{#if draft !== m.role}
								{#if confirmRole === m.userId}
									<span class="text-sm">{t('households.confirmLowerRole')}</span>
									<Button
										size="sm"
										variant="outline"
										aria-label={t('households.role.saveOf', { name: m.displayName })}
										disabled={roleBusy}
										onclick={() => void applyRole(m)}
									>
										{t('common.save')}
									</Button>
									<Button size="sm" variant="ghost" onclick={() => (confirmRole = '')}>
										{t('common.cancel')}
									</Button>
								{:else}
									<Button
										size="sm"
										variant="outline"
										aria-label={t('households.role.saveOf', { name: m.displayName })}
										disabled={roleBusy}
										onclick={() => pressRole(m)}
									>
										{t('common.save')}
									</Button>
								{/if}
							{/if}
						{:else}
							<Badge variant="outline">{t(`households.role.${m.role}`)}</Badge>
						{/if}
						{#if self || isAdmin}
							{#if leaving === m.userId}
								<span class="text-sm">
									{self ? t('households.confirmLeave') : t('households.confirmRemove')}
								</span>
								<Button
									size="sm"
									variant="destructive"
									disabled={leaveBusy}
									onclick={() => leave(m)}
								>
									{self ? t('households.leave') : t('households.remove')}
								</Button>
								<Button size="sm" variant="ghost" onclick={() => (leaving = '')}>
									{t('common.cancel')}
								</Button>
							{:else}
								<Button
									size="sm"
									variant="ghost"
									aria-label={self
										? t('households.leaveLabel', { household: household.name })
										: t('households.removeLabel', { name: m.displayName })}
									onclick={() => {
										leaveError = '';
										leaving = m.userId;
									}}
								>
									{self ? t('households.leave') : t('households.remove')}
								</Button>
							{/if}
						{/if}
					</div>
				{/each}
			</Card.Root>

			{#if isAdmin}
				{#if sent.length > 0}
					<h3 class="mt-4 px-1 text-base font-semibold">
						{t('households.sent.title')}
					</h3>
					<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
						{#each sent as s (s.id)}
							<div class="flex flex-wrap items-center gap-3 px-5 py-3">
								<div class="flex min-w-0 flex-1 flex-col gap-0.5">
									<span class="truncate font-medium">{s.inviteeLogin}</span>
									<span class="text-sm text-muted-foreground">
										{t('households.sent.expires', { date: formatDate(s.expiresAt) })}
										{#if s.from}
											· {t('households.sent.from', { date: formatDate(`${s.from}T00:00:00`) })}
										{/if}
									</span>
								</div>
								<Badge variant="outline">{t(`households.role.${s.role}`)}</Badge>
								{#if s.status === 'undelivered'}
									<Badge variant="destructive">{t('households.sent.undelivered')}</Badge>
								{:else}
									<Badge variant="secondary">{t('households.sent.pending')}</Badge>
								{/if}
								<Button
									size="sm"
									variant="ghost"
									aria-label={t('households.sent.revokeLabel', { login: s.inviteeLogin })}
									onclick={() => revoke(s.id)}
								>
									{t('households.sent.revoke')}
								</Button>
							</div>
						{/each}
					</Card.Root>
				{/if}
				<Card.Root class="mt-4 rounded-2xl border-none shadow-sm">
					<Card.Header>
						<Card.Title>{t('households.invite.title')}</Card.Title>
						<Card.Description>{t('households.invite.description')}</Card.Description>
					</Card.Header>
					<Card.Content>
						<form class="flex flex-col gap-4" onsubmit={sendInvite}>
							<FormError message={inviteError} />
							<div class="grid gap-4 sm:grid-cols-[2fr_1fr]">
								<div class="grid gap-2">
									<Label for="inv-login">{t('auth.field.login')}</Label>
									<Input
										id="inv-login"
										required
										maxlength={191}
										autocomplete="off"
										bind:value={invite.login}
									/>
								</div>
								<div class="grid gap-2">
									<Label for="inv-role">{t('households.field.role')}</Label>
									<select id="inv-role" class={SELECT_CLASS} bind:value={invite.role}>
										<option value="member">{t('households.role.member')}</option>
										<option value="admin">{t('households.role.admin')}</option>
									</select>
								</div>
							</div>
							{#if household.kind === 'trip'}
								<TripFrom id="inv-from" householdId={household.id} bind:value={invite.from} />
							{/if}
							<Button type="submit" disabled={inviting}>{t('households.invite.submit')}</Button>
						</form>
					</Card.Content>
				</Card.Root>
			{/if}
		</section>

		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Header>
				<Card.Title>{t('households.settings.title')}</Card.Title>
			</Card.Header>
			<Card.Content>
				{#if isAdmin}
					<form
						class="flex flex-col gap-4"
						onsubmit={(e) => {
							e.preventDefault();
							void put(household);
						}}
					>
						<FormError message={settingsError} />
						<div class="grid gap-4 sm:grid-cols-[2fr_1fr]">
							<div class="grid gap-2">
								<Label for="hs-name">{t('households.field.name')}</Label>
								<Input id="hs-name" required maxlength={100} bind:value={settings.name} />
							</div>
							<div class="grid gap-2">
								<Label for="hs-currency">{t('households.field.referenceCurrency')}</Label>
								<Input
									id="hs-currency"
									required
									maxlength={3}
									class="uppercase"
									bind:value={settings.currency}
								/>
							</div>
						</div>
						<div class="grid gap-2">
							<Label for="hs-zone">{t('households.timezone.title')}</Label>
							<select id="hs-zone" class={SELECT_CLASS} bind:value={settings.timezone}>
								{#each allZones(household.timezone) as z (z)}<option value={z}>{z}</option>{/each}
							</select>
							<p class="text-xs text-muted-foreground">{t('households.timezone.hint')}</p>
						</div>
						<div class="flex flex-wrap gap-2">
							<Button type="submit" disabled={saving}>{t('common.save')}</Button>
							{#if !household.archived}
								<Button
									variant="outline"
									disabled={saving}
									onclick={() => put(household, { archived: true })}
								>
									{t(household.kind === 'trip' ? 'households.endTrip' : 'households.archive')}
								</Button>
							{/if}
							{#if members.length === 1}
								{#if deleting}
									<Button variant="destructive" disabled={saving} onclick={() => remove(household)}>
										{t('households.delete.confirm')}
									</Button>
									<Button variant="ghost" onclick={() => (deleting = false)}>
										{t('common.cancel')}
									</Button>
								{:else}
									<Button variant="ghost" onclick={() => (deleting = true)}>
										{t('households.delete')}
									</Button>
								{/if}
							{/if}
						</div>
						<p class="text-xs text-muted-foreground">{t('households.archive.hint')}</p>
					</form>
				{:else}
					<p class="text-sm">{household.referenceCurrency} · {household.timezone}</p>
				{/if}
			</Card.Content>
		</Card.Root>

		<FxRates
			householdId={household.id}
			householdName={household.name}
			referenceCurrency={household.referenceCurrency}
			{isAdmin}
		/>
	{/if}

	{#if households.archived.length > 0}
		<section class="space-y-2">
			<h2 class="px-1 text-lg font-semibold">{t('households.archived.title')}</h2>
			{#if !household}<FormError message={settingsError} />{/if}
			<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
				{#each households.archived as h (h.id)}
					<div class="flex items-center gap-3 px-5 py-3">
						<span class="flex-1 font-medium">{h.name}</span>
						<Button size="sm" variant="ghost" onclick={() => households.select(h.id)}>
							{t('households.open')}
						</Button>
						{#if archivedAdmins.has(h.id)}
							<Button size="sm" variant="outline" disabled={saving} onclick={() => restore(h)}>
								{t('households.restore')}
							</Button>
						{/if}
					</div>
				{/each}
			</Card.Root>
		</section>
	{/if}

	<Card.Root class="rounded-2xl border-none shadow-sm">
		<Card.Header>
			<Card.Title>{t('households.create.title')}</Card.Title>
		</Card.Header>
		<Card.Content>
			<form class="flex flex-col gap-4" onsubmit={createHousehold}>
				<FormError message={createError} />
				<div class="grid gap-4 sm:grid-cols-[2fr_1fr]">
					<div class="grid gap-2">
						<Label for="hh-name">{t('households.field.name')}</Label>
						<Input id="hh-name" required maxlength={100} bind:value={create.name} />
					</div>
					<div class="grid gap-2">
						<Label for="hh-currency">{t('households.field.referenceCurrency')}</Label>
						<Input
							id="hh-currency"
							required
							maxlength={3}
							class="uppercase"
							bind:value={create.referenceCurrency}
						/>
					</div>
				</div>
				<div class="grid gap-2">
					<Label for="hh-kind">{t('households.field.kind')}</Label>
					<select id="hh-kind" class={SELECT_CLASS} bind:value={create.kind}>
						<option value="home">{t('households.kind.home')}</option>
						<option value="trip">{t('households.kind.trip')}</option>
					</select>
					<p class="text-sm text-muted-foreground">{t('households.kind.hint')}</p>
				</div>
				<Button type="submit" disabled={creating}>{t('households.create.submit')}</Button>
			</form>
		</Card.Content>
	</Card.Root>
</div>
