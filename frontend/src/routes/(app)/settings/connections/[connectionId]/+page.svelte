<script lang="ts">
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import {
		allDecided,
		undecidedCount,
		linkedAccountIds,
		mappableAccounts,
		candidateAccounts,
		defaultAccountName,
		initialChoice,
		toMappings,
		type BankConnection,
		type Choice
	} from '#lib/connections/mapping.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { loadAccounts, loadMembers, SELECT_CLASS, type Account } from '#lib/ledger/data.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';

	const id = $derived(page.params.connectionId ?? '');
	const fresh = $derived(page.url.searchParams.has('new'));

	/** The names of the Accounts the User sees, for a bank account another Member already feeds. */
	let sharedNames = $state.raw(new Map<string, string>());
	let connection = $state<BankConnection | null>(null);
	/** Accounts the User may map to, already filtered (own or admin-joint, not archived, not linked elsewhere). */
	let accounts = $state<Account[]>([]);
	let choices = $state<Record<string, Choice>>({});
	let loadError = $state('');
	let error = $state('');
	let busy = $state(false);

	/** The Accounts the User may map to (ADR 0008): see mappableAccounts. */
	async function loadMappable(): Promise<
		{ ok: true; data: Account[] } | { ok: false; message: string }
	> {
		const me = session.user?.id ?? '';
		const [a, list, hs] = await Promise.all([
			loadAccounts(),
			request(api.GET('/connections')),
			request(api.GET('/households'))
		]);
		if (!a.ok) return a;
		sharedNames = new Map(a.data.map((x) => [x.id, x.name]));
		if (!list.ok) return list;
		if (!hs.ok) return hs;
		const members = await Promise.all(hs.data.map((h) => loadMembers(h.id)));
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- local value, not state
		const admin = new Set<string>();
		hs.data.forEach((h, i) => {
			const m = members[i];
			if (m.ok && m.data.some((x) => x.userId === me && x.role === 'admin')) admin.add(h.id);
		});
		return { ok: true, data: mappableAccounts(a.data, me, admin, linkedAccountIds(list.data, id)) };
	}

	async function load() {
		const [c, a] = await Promise.all([
			request(api.GET('/connections/{connectionId}', { params: { path: { connectionId: id } } })),
			loadMappable()
		]);
		if (!c.ok) {
			loadError = c.message;
			return;
		}
		if (!a.ok) {
			loadError = a.message;
			return;
		}
		connection = c.data;
		accounts = a.data;
		choices = Object.fromEntries(
			c.data.accounts.map((ba) => [ba.externalId, initialChoice(ba, a.data)])
		);
	}
	void load();

	/** The <select> value of a choice, and back. */
	function valueOf(c: Choice): string {
		return c.kind === 'existing' ? `acc:${c.accountId}` : c.kind;
	}
	function pick(externalId: string, value: string, name: string) {
		if (value.startsWith('acc:'))
			choices[externalId] = { kind: 'existing', accountId: value.slice(4) };
		else if (value === 'new') choices[externalId] = { kind: 'new', name };
		else if (value === 'ignore') choices[externalId] = { kind: 'ignore' };
		else choices[externalId] = { kind: 'unset' };
	}

	const complete = $derived(connection ? allDecided(choices, connection.accounts) : false);
	const feedsSomething = $derived(
		Object.values(choices).some((c) => c.kind === 'existing' || c.kind === 'new')
	);

	/** The existing Accounts picked so far: the server does not say which one another connection already feeds. */
	function chosenNames(): string {
		const picked = new Set(
			Object.values(choices).flatMap((c) => (c.kind === 'existing' ? [c.accountId] : []))
		);
		return accounts
			.filter((a) => picked.has(a.id))
			.map((a) => a.name)
			.join(', ');
	}

	async function refreshDetails() {
		busy = true;
		error = '';
		try {
			const res = await request(
				api.POST('/connections/{connectionId}/refresh', { params: { path: { connectionId: id } } })
			);
			if (!res.ok) {
				error = res.message;
				return;
			}
			toast.success(t('bank.refresh.started'));
			const c = await request(
				api.GET('/connections/{connectionId}', { params: { path: { connectionId: id } } })
			);
			if (c.ok) connection = c.data;
		} finally {
			busy = false;
		}
	}

	// while a re-sync is under way, follow its progress (it ends on its own)
	$effect(() => {
		if (!connection?.resyncing) return;
		const timer = setInterval(async () => {
			const c = await request(
				api.GET('/connections/{connectionId}', { params: { path: { connectionId: id } } })
			);
			if (c.ok) connection = c.data;
		}, 20000);
		return () => clearInterval(timer);
	});

	async function save(thenSync: boolean) {
		if (!connection) return;
		busy = true;
		error = '';
		try {
			const res = await request(
				api.PUT('/connections/{connectionId}/accounts', {
					params: { path: { connectionId: id } },
					body: { mappings: toMappings(choices, connection.accounts) }
				})
			);
			if (!res.ok) {
				error =
					res.code === 'account_already_linked'
						? t('bank.map.alreadyLinked', { names: chosenNames() })
						: res.message;
				return;
			}
			connection = res.data;
			// new Accounts now exist: refresh the pickers, and rebuild the choices only when that worked
			const a = await loadMappable();
			if (a.ok) {
				accounts = a.data;
				choices = Object.fromEntries(
					res.data.accounts.map((ba) => [ba.externalId, initialChoice(ba, a.data)])
				);
			}
			if (!thenSync) {
				toast.success(t('bank.map.saved'));
				return;
			}
			const s = await request(
				api.POST('/connections/{connectionId}/sync', { params: { path: { connectionId: id } } })
			);
			if (s.ok) {
				connection = s.data.connection;
				toast.success(
					t('bank.sync.done', {
						added: s.data.added,
						updated: s.data.updated,
						removed: s.data.removed
					})
				);
			} else error = s.message;
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head>
	<title>{pageTitle(t('bank.map.title'))}</title>
</svelte:head>

<p class="mb-2 text-sm">
	<a class="text-muted-foreground hover:underline" href={resolve('/(app)/settings/connections')}>
		← {t('bank.title')}
	</a>
</p>

{#if loadError}
	<FormError message={loadError} />
	<Button variant="outline" onclick={load}>{t('error.retry')}</Button>
{:else if !connection}
	<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
{:else}
	<h1 class="mb-2 text-3xl font-semibold tracking-tight">{connection.institutionName}</h1>
	<p class="mb-6 text-sm text-muted-foreground">
		{fresh ? t('bank.map.intro') : t('bank.map.description')}
	</p>
	<FormError message={error} />
	<ul class="mb-6 flex flex-col gap-4">
		{#each connection.accounts as ba (ba.externalId)}
			{@const choice = choices[ba.externalId] ?? { kind: 'unset' }}
			{@const candidates = candidateAccounts(ba, accounts)}
			<li>
				<Card.Root>
					<Card.Header>
						<Card.Title>
							{ba.name}{ba.mask ? ` ··${ba.mask}` : ''}
						</Card.Title>
						<Card.Description>
							{[ba.subtype ?? ba.type, ba.currency].filter(Boolean).join(' · ')}
						</Card.Description>
					</Card.Header>
					<Card.Content class="flex flex-col gap-3">
						{#if ba.sharedAccountId}
							<p class="text-sm text-muted-foreground">
								{t(ba.ignored ? 'bank.map.shared' : 'bank.map.sharedTwice', {
									name: sharedNames.get(ba.sharedAccountId) ?? '…'
								})}
							</p>
						{/if}
						{#if !ba.currency}
							<p class="text-sm text-muted-foreground">{t('bank.map.noCurrency')}</p>
						{/if}
						<select
							class={SELECT_CLASS}
							aria-label={t('bank.map.choose')}
							value={valueOf(choice)}
							disabled={busy || !ba.currency}
							onchange={(e) => pick(ba.externalId, e.currentTarget.value, defaultAccountName(ba))}
						>
							<option value="unset" disabled>{t('bank.map.choose')}</option>
							{#each candidates as a (a.id)}
								<option value={`acc:${a.id}`}>{t('bank.map.existing', { name: a.name })}</option>
							{/each}
							<option value="new">{t('bank.map.new')}</option>
							<option value="ignore">{t('bank.map.ignore')}</option>
						</select>
						{#if choice.kind === 'new'}
							<Input
								aria-label={t('bank.map.newName')}
								bind:value={choice.name}
								maxlength={100}
								disabled={busy}
							/>
						{/if}
					</Card.Content>
				</Card.Root>
			</li>
		{/each}
	</ul>
	<div class="flex flex-wrap gap-2">
		<Button disabled={busy || !complete || !feedsSomething} onclick={() => save(true)}>
			{busy ? t('common.loading') : t('bank.map.saveSync')}
		</Button>
		<Button variant="outline" disabled={busy || !complete} onclick={() => save(false)}>
			{t('common.save')}
		</Button>
	</div>
	{#if !complete}
		<p class="mt-3 text-sm text-muted-foreground">{t('bank.map.incomplete')}</p>
	{/if}
	{#if connection.status !== 'login_required' && connection.errorCode !== 'TOKEN_UNREADABLE'}
		<details class="mt-8 rounded-xl bg-card p-4 ring-1 ring-border" open={connection.resyncing}>
			<summary class="cursor-pointer text-sm font-medium">{t('bank.advanced')}</summary>
			<div class="mt-3 flex flex-col gap-3">
				<p class="text-sm text-muted-foreground">{t('bank.refresh.explain')}</p>
				{#if connection.resyncing}
					<p class="text-sm text-muted-foreground">{t('bank.refresh.running')}</p>
				{/if}
				<div>
					<Button
						variant="outline"
						disabled={busy || undecidedCount(connection) > 0 || connection.resyncing}
						onclick={refreshDetails}
					>
						{connection.resyncing ? t('bank.refresh.inProgress') : t('bank.refresh')}
					</Button>
				</div>
			</div>
		</details>
	{/if}
{/if}
