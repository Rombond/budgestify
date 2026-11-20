<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import SplitRuleForm from '#lib/components/app/split-rule-form.svelte';
	import { splitRuleText } from '#lib/components/app/split-rule-text.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { request } from '#lib/ledger/request.js';
	import { loadParticipants } from '#lib/sharing/data.js';
	import {
		withoutFormer,
		type Participant,
		type SplitKind,
		type SplitRule
	} from '#lib/sharing/split.js';

	/** The Split rule override of a Shared Recurring charge, or of a Shared Transaction (with its payer). */
	let {
		householdId,
		trip,
		chargeId,
		transactionId,
		currency,
		total,
		payerAllowed = false
	}: {
		householdId: string;
		/** A trip Household: it has Guests, and a joint-Account line may name its payer. */
		trip: boolean;
		chargeId?: string;
		transactionId?: string;
		/** A Transaction's currency and absolute amount in minor units (exact amounts). */
		currency?: string;
		total?: bigint;
		/** The line is on a trip's joint Account and the User may set its payer. */
		payerAllowed?: boolean;
	} = $props();

	let participants = $state<Participant[]>([]);
	let rule = $state<SplitRule | null>(null);
	/** The payer as saved, and the one picked in the select (not saved yet). */
	let savedPaidBy = $state('');
	let paidBy = $state('');
	// bumped by every load, so an older answer never overwrites a newer one
	let generation = 0;
	let loaded = $state(false);
	let loadError = $state('');
	let error = $state('');
	let busy = $state(false);
	let editing = $state(false);
	// bumped to restart the form from the saved rule
	let version = $state(0);

	const decimal = decimalSeparator();
	const kinds = $derived<SplitKind[]>(
		transactionId
			? ['equal', 'income_proportional', 'fixed_shares', 'exact_amounts']
			: ['equal', 'income_proportional', 'fixed_shares']
	);
	const names = $derived(new Map(participants.map((p) => [p.id, p.name])));
	const nameOf = (id: string) => names.get(id) ?? t('split.former');

	async function load(isStale: () => boolean = () => false) {
		const people = await loadParticipants(householdId, trip);
		const sharing = chargeId
			? await request(
					api.GET('/recurring-charges/{chargeId}/split-rule', {
						params: { path: { chargeId } }
					})
				)
			: await request(
					api.GET('/transactions/{transactionId}/sharing', {
						params: { path: { transactionId: transactionId! } }
					})
				);
		if (isStale()) return;
		if (!people.ok) loadError = people.message;
		else if (!sharing.ok) loadError = sharing.message;
		else {
			participants = people.data;
			if ('rule' in sharing.data) rule = sharing.data.rule;
			else {
				rule = sharing.data.splitRule;
				savedPaidBy = sharing.data.paidByMemberId ?? '';
				paidBy = savedPaidBy;
			}
		}
		loaded = true;
	}

	const reload = () => {
		const g = ++generation;
		return load(() => g !== generation);
	};

	$effect(() => {
		// reload for another household, charge or line
		void [householdId, chargeId, transactionId];
		loaded = false;
		loadError = '';
		editing = false;
		void reload();
		return () => {
			generation++;
		};
	});

	/** Saves the picked payer with the saved rule, minus former Members (the server refuses them). */
	function savePayer() {
		let keep = rule;
		if (rule) {
			keep = withoutFormer(
				rule,
				participants.map((p) => p.id)
			);
			if (!keep) {
				error = t('split.error.formerInRule');
				return;
			}
		}
		void save(keep, paidBy);
	}

	/** Saves a rule and/or payer; with neither, the override is removed. */
	async function save(next: SplitRule | null, payer: string) {
		busy = true;
		error = '';
		let res;
		if (chargeId) {
			const path = { params: { path: { chargeId } } };
			res = next
				? await request(
						api.PUT('/recurring-charges/{chargeId}/split-rule', { ...path, body: next })
					)
				: await request(api.DELETE('/recurring-charges/{chargeId}/split-rule', path));
		} else {
			const path = { params: { path: { transactionId: transactionId! } } };
			res =
				next || payer
					? await request(
							api.PUT('/transactions/{transactionId}/sharing', {
								...path,
								body: { splitRule: next ?? undefined, paidByMemberId: payer || undefined }
							})
						)
					: await request(api.DELETE('/transactions/{transactionId}/sharing', path));
		}
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('split.saved'));
		editing = false;
		version++;
		await reload();
	}
</script>

<Card.Root class="rounded-2xl border-none shadow-sm">
	<Card.Header>
		<Card.Title>{t('split.title')}</Card.Title>
		<Card.Description>
			{chargeId ? t('split.charge.description') : t('split.transaction.description')}
		</Card.Description>
	</Card.Header>
	<Card.Content class="flex flex-col gap-4">
		<FormError message={loadError} />
		{#if !loaded}
			<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
		{:else if !loadError}
			<p class="text-sm">
				{#if rule}
					<span class="font-medium">{t('split.override')}</span>
					{splitRuleText(rule, nameOf, decimal)}
				{:else}
					<span class="text-muted-foreground">{t('split.followsDefault')}</span>
				{/if}
			</p>
			<FormError message={editing ? '' : error} />

			{#if editing}
				{#key version}
					<SplitRuleForm
						{participants}
						{rule}
						{kinds}
						allowSubset
						{currency}
						{total}
						submitLabel={t('common.save')}
						{busy}
						{error}
						onsubmit={(next) => save(next, savedPaidBy)}
					/>
				{/key}
				<Button variant="ghost" onclick={() => (editing = false)}>{t('common.cancel')}</Button>
			{:else}
				<div class="flex flex-wrap gap-2">
					<Button variant="outline" onclick={() => (editing = true)}>
						{rule ? t('split.change') : t('split.override.set')}
					</Button>
					{#if rule}
						<Button variant="outline" disabled={busy} onclick={() => save(null, savedPaidBy)}>
							{t('split.backToDefault')}
						</Button>
					{/if}
				</div>
			{/if}

			{#if transactionId && payerAllowed}
				<div class="grid gap-2 border-t pt-4">
					<Label for="split-payer">{t('split.payer.label')}</Label>
					<p class="text-sm text-muted-foreground">{t('split.payer.hint')}</p>
					<div class="flex flex-wrap gap-2">
						<select id="split-payer" class="{SELECT_CLASS} max-w-64" bind:value={paidBy}>
							<option value="">{t('split.payer.none')}</option>
							{#each participants as p (p.id)}
								<option value={p.id}>{p.name}</option>
							{/each}
						</select>
						<Button variant="outline" disabled={busy} onclick={savePayer}>
							{t('split.payer.save')}
						</Button>
					</div>
				</div>
			{/if}
		{/if}
	</Card.Content>
</Card.Root>
