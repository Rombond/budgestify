<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { loadMembers, SELECT_CLASS, type Account } from '#lib/ledger/data.js';
	import { households, type Household } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import { session } from '#lib/session.svelte.js';
	import type { components } from '#lib/api/schema.js';

	type MoveReason = NonNullable<components['schemas']['Error']['reason']>;

	/**
	 * Moves a personal Account into a Household the User administers, or a joint Account back to personal
	 * (ADR 0004). Every line follows the Account, so a confirmation spells out who will see what.
	 */
	let { account, onmoved }: { account: Account; onmoved: (a: Account) => void } = $props();

	let admin = $state<Household[]>([]);
	let target = $state('');
	let confirming = $state(false);
	let understood = $state(false);
	let error = $state('');
	let busy = $state(false);

	const joint = $derived(Boolean(account.householdId));
	// the effect below follows these two, not the Account object (a reload gives a new one)
	const householdKey = $derived(account.householdId);
	const targetHousehold = $derived(admin.find((h) => h.id === target) ?? null);
	const ownHousehold = $derived(households.list.find((h) => h.id === account.householdId) ?? null);

	// the Households this User administers (only they may receive an Account, or give one back)
	$effect(() => {
		const me = session.user?.id;
		const key = householdKey;
		const candidates = households.list.filter((h) => !key || h.id === key);
		let stale = false;
		void Promise.all(candidates.map((h) => loadMembers(h.id))).then((results) => {
			if (stale) return;
			admin = candidates.filter((_, i) => {
				const r = results[i];
				return r.ok && r.data.some((m) => m.userId === me && m.role === 'admin');
			});
			if (!admin.some((h) => h.id === target)) target = admin[0]?.id ?? '';
		});
		return () => {
			stale = true;
		};
	});

	// a personal Account of someone else cannot show up here, but a joint one of a Household where the User is a
	// plain Member offers nothing
	const canMove = $derived(
		joint ? admin.length > 0 : admin.length > 0 && account.ownerUserId === session.user?.id
	);

	async function move() {
		busy = true;
		error = '';
		const res = await request(
			api.POST('/accounts/{accountId}/move', {
				params: { path: { accountId: account.id } },
				body: joint ? {} : { householdId: target }
			})
		);
		busy = false;
		if (!res.ok) {
			error =
				res.code === 'account_move_blocked' && res.reason
					? t(`accounts.move.blocked.${res.reason as MoveReason}`)
					: res.message;
			return;
		}
		toast.success(joint ? t('accounts.move.doneOut') : t('accounts.move.doneIn'));
		confirming = false;
		understood = false;
		onmoved(res.data);
	}
</script>

{#if canMove}
	<Card.Root class="mt-8 rounded-2xl border-none shadow-sm">
		<Card.Header>
			<Card.Title>{t('accounts.move.title')}</Card.Title>
			<Card.Description>
				{joint
					? t('accounts.move.introOut', { household: ownHousehold?.name ?? '' })
					: t('accounts.move.introIn')}
			</Card.Description>
		</Card.Header>
		<Card.Content class="flex flex-col gap-4">
			<FormError message={error} />
			{#if !confirming}
				{#if !joint}
					<div class="grid max-w-sm gap-2">
						<Label for="move-target">{t('accounts.move.household')}</Label>
						<select id="move-target" class={SELECT_CLASS} bind:value={target}>
							{#each admin as h (h.id)}
								<option value={h.id}>{h.name}</option>
							{/each}
						</select>
					</div>
				{/if}
				<Button variant="outline" class="w-fit" onclick={() => (confirming = true)}>
					{joint ? t('accounts.move.startOut') : t('accounts.move.startIn')}
				</Button>
			{:else}
				<div
					class="flex flex-col gap-3 rounded-xl border border-amber-500/40 bg-amber-500/10 p-4 text-sm"
					role="alert"
				>
					<p class="font-medium">
						{joint
							? t('accounts.move.confirmOutTitle', { name: account.name })
							: t('accounts.move.confirmInTitle', {
									name: account.name,
									household: targetHousehold?.name ?? ''
								})}
					</p>
					{#if joint}
						<ul class="list-disc space-y-1 pl-5">
							<li>{t('accounts.move.out.1', { household: ownHousehold?.name ?? '' })}</li>
							<li>{t('accounts.move.out.2')}</li>
							<li>{t('accounts.move.out.3')}</li>
						</ul>
					{:else}
						<ul class="list-disc space-y-1 pl-5">
							<li>{t('accounts.move.in.1', { household: targetHousehold?.name ?? '' })}</li>
							<li>{t('accounts.move.in.2')}</li>
							<li>{t('accounts.move.in.3')}</li>
						</ul>
					{/if}
					<p class="text-muted-foreground">{t('accounts.move.blockers')}</p>
					<label class="flex items-center gap-2 font-medium">
						<input type="checkbox" bind:checked={understood} />
						{t('accounts.move.understood')}
					</label>
					<div class="flex gap-2">
						<Button disabled={!understood || busy} onclick={move}>
							{joint ? t('accounts.move.confirmOut') : t('accounts.move.confirmIn')}
						</Button>
						<Button
							variant="ghost"
							onclick={() => {
								confirming = false;
								understood = false;
							}}
						>
							{t('common.cancel')}
						</Button>
					</div>
				</div>
			{/if}
		</Card.Content>
	</Card.Root>
{/if}
