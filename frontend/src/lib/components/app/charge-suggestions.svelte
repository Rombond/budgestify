<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import ChargeForm from '#lib/components/app/charge-form.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { ruleText } from '#lib/components/app/rule-text.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import {
		acceptBody,
		canCreateRule,
		draftOfSuggestion,
		suggestionKey,
		type ChargeSuggestion
	} from '#lib/ledger/charge-suggestions.js';
	import { loadAccounts, type Account } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { announceUndo, undoRun } from '#lib/ledger/runs.js';

	/** "Suggested from your transactions": Recurring charges found in past Transactions, each accepted or ignored. */
	let { onaccepted }: { onaccepted: () => void } = $props();

	let suggestions = $state<ChargeSuggestion[]>([]);
	let accounts = $state<Account[]>([]);
	let error = $state('');
	let busy = $state(false);
	/** The suggestion being accepted: its form is open. */
	let accepting = $state<string | null>(null);
	let matchPast = $state(true);
	let createRule = $state(false);

	$effect(() => {
		if (!households.loaded) return;
		const householdId = households.selected?.id;
		let stale = false;
		void Promise.all([
			request(
				api.GET('/recurring-charges/suggestions', {
					params: { query: householdId ? { householdId } : {} }
				})
			),
			loadAccounts()
		]).then(([list, accs]) => {
			if (stale) return;
			if (list.ok) suggestions = list.data;
			else error = list.message;
			accounts = accs.ok ? accs.data.filter((a) => !a.archived) : [];
		});
		return () => {
			stale = true;
		};
	});

	const accountName = $derived(new Map(accounts.map((a) => [a.id, a.name])));

	async function ignore(s: ChargeSuggestion) {
		busy = true;
		error = '';
		const res = await request(
			api.POST('/recurring-charges/suggestions/dismiss', {
				body: { scope: s.scope, merchantKey: s.merchantKey, sign: s.sign, accountId: s.accountId }
			})
		);
		busy = false;
		if (res.ok) suggestions = suggestions.filter((x) => x !== s);
		else error = res.message;
	}

	/** Sends the edited charge; remembers the run so the toast can offer Undo. */
	function submitterOf(s: ChargeSuggestion) {
		return async (charge: Parameters<typeof acceptBody>[1]) => {
			const res = await request(
				api.POST('/recurring-charges/suggestions/accept', {
					body: acceptBody(s, charge, { matchPast, createRule })
				})
			);
			if (!res.ok) return res;
			const { runId, matched, matchFailed } = res.data;
			suggestions = suggestions.filter((x) => x !== s);
			accepting = null;
			if (runId) {
				toast.success(t('recurring.suggested.accepted.matched', { count: matched }), {
					duration: 12_000,
					action: {
						label: t('recurring.suggested.undo'),
						onClick: () => {
							void undoRun(runId).then((u) => {
								if (u.ok) announceUndo(u.data);
								else toast.error(u.message);
								onaccepted();
							});
						}
					}
				});
			} else if (matchFailed) toast.warning(t('recurring.suggested.accepted.matchFailed'));
			else toast.success(t('recurring.suggested.accepted'));
			onaccepted();
			return { ok: true, data: res.data.charge } as const;
		};
	}

	function open(s: ChargeSuggestion) {
		accepting = suggestionKey(s);
		matchPast = true;
		createRule = false;
	}
</script>

{#if suggestions.length > 0 || error}
	<section class="mb-8 space-y-3" aria-labelledby="recurring-suggested">
		<h2 id="recurring-suggested" class="text-lg font-semibold">{t('recurring.suggested.title')}</h2>
		<p class="text-sm text-muted-foreground">{t('recurring.suggested.hint')}</p>
		<FormError message={error} />
		{#each suggestions as s (suggestionKey(s))}
			{@const key = suggestionKey(s)}
			<Card.Root class="gap-3 rounded-2xl border-none shadow-sm">
				<Card.Content class="flex flex-col gap-3">
					<div class="flex flex-wrap items-start justify-between gap-3">
						<div class="min-w-0">
							<h3 class="truncate font-medium">{s.merchant}</h3>
							<p class="text-sm text-muted-foreground">{ruleText(s.schedule)}</p>
							<p class="text-xs text-muted-foreground">
								{t('recurring.suggested.seen', {
									count: s.occurrences,
									last: formatDate(s.to + 'T00:00:00'),
									account: accountName.get(s.accountId) ?? '…'
								})}
								{#if !s.amountFixed}· {t('recurring.suggested.median')}{/if}
							</p>
						</div>
						<span class="font-medium tabular-nums">
							{formatMoney(minorOf(s.amount), s.amount.currency)}
						</span>
					</div>
					{#if accepting === key}
						<div class="flex flex-col gap-2 rounded-lg border p-3">
							<label class="flex items-center gap-2 text-sm">
								<input type="checkbox" bind:checked={matchPast} />
								{t('recurring.suggested.matchPast', { count: s.pastLines })}
							</label>
							{#if canCreateRule(s)}
								<label class="flex items-center gap-2 text-sm">
									<input type="checkbox" bind:checked={createRule} />
									{t('recurring.suggested.createRule')}
								</label>
								<p class="text-xs text-muted-foreground">{t('recurring.suggested.ruleHint')}</p>
							{/if}
							<p class="text-xs text-muted-foreground">{t('recurring.suggested.startHint')}</p>
							<!-- the start date depends on matching the past: changing the box restarts the form -->
							{#key matchPast}
								<ChargeForm
									{accounts}
									draft={draftOfSuggestion(s, matchPast)}
									submitter={submitterOf(s)}
									submitLabel={t('recurring.suggested.accept')}
									onsaved={() => {}}
								/>
							{/key}
							<Button variant="ghost" class="self-start" onclick={() => (accepting = null)}>
								{t('common.cancel')}
							</Button>
						</div>
					{:else}
						<div class="flex gap-2">
							<Button disabled={busy} onclick={() => open(s)}>
								{t('recurring.suggested.accept')}
							</Button>
							<Button variant="outline" disabled={busy} onclick={() => ignore(s)}>
								{t('recurring.suggested.ignore')}
							</Button>
						</div>
					{/if}
				</Card.Content>
			</Card.Root>
		{/each}
	</section>
{/if}
