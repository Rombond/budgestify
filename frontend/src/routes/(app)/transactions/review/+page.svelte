<script lang="ts">
	import { resolve } from '$app/paths';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import ReviewGroup from '#lib/components/app/review-group.svelte';
	import ReviewRuns from '#lib/components/app/review-runs.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { hasMerchantRule } from '#lib/ledger/rules.js';
	import { loadCategoryGroups, type CategoryGroup } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import {
		ACCEPT_THRESHOLD,
		MAX_RUN_GROUPS,
		acceptAllGroups,
		acceptCount,
		chosenCategory,
		chunk,
		groupKey,
		groupRule,
		runGroup,
		splitGroups,
		type SuggestionGroup
	} from '#lib/ledger/review.js';
	import {
		announceRuns,
		createMerchantRule,
		createRun,
		type RunInput,
		type RunResult
	} from '#lib/ledger/runs.js';

	let suggestions = $state<{ uncategorised: number; groups: SuggestionGroup[] } | null>(null);
	let categories = $state<CategoryGroup[]>([]);
	let picks = $state<Record<string, string>>({});
	// groups skipped for now (this visit only: nothing is stored)
	const skipped = new SvelteSet<string>();
	let error = $state('');
	let busy = $state(false);
	let confirming = $state(false);
	// bumped after each run, to reload the drawer's list
	let runVersion = $state(0);

	const householdId = $derived(households.selected?.id);

	// only the latest load may write (the Household can change while one is running)
	let seq = 0;
	async function load(scope: string | undefined) {
		const mine = ++seq;
		const res = await request(
			api.GET('/categorisation/suggestions', {
				params: { query: scope ? { householdId: scope } : {} }
			})
		);
		if (mine !== seq) return;
		if (res.ok) {
			suggestions = res.data;
			error = '';
		} else error = res.message;
	}

	$effect(() => {
		if (!households.loaded) return;
		const scope = householdId;
		suggestions = null;
		skipped.clear();
		void load(scope);
	});

	// the category trees the groups may use: the Household's, or the personal one and every Household's
	$effect(() => {
		if (!households.loaded) return;
		const selected = households.selected;
		const trees = selected
			? [{ householdId: selected.id, label: selected.name }]
			: [
					{ label: t('shell.personal') },
					...households.list.map((h) => ({ householdId: h.id, label: h.name }))
				];
		let stale = false;
		void loadCategoryGroups(trees).then((groups) => {
			if (!stale) categories = groups;
		});
		return () => {
			stale = true;
		};
	});

	const optionsOf = (g: SuggestionGroup) =>
		categories.find((c) => (c.householdId ?? '') === (g.householdId ?? ''))?.options ?? [];

	const split = $derived(splitGroups(suggestions?.groups ?? []));
	const shown = $derived(split.review.filter((g) => !skipped.has(groupKey(g))));
	// what "Accept all" would take: the confirmation and the runs both come from this list
	const acceptance = $derived(acceptAllGroups(shown, picks, skipped));
	const all = $derived(acceptCount(acceptance));

	// one or more requests (a long list is cut in pieces), then one toast with Undo for all of them
	async function runAll(bodies: RunInput[]) {
		busy = true;
		error = '';
		confirming = false;
		const done: RunResult[] = [];
		for (const body of bodies) {
			const res = await createRun(body);
			if (!res.ok) {
				error = res.message;
				break;
			}
			done.push(res.data);
		}
		busy = false;
		if (done.length > 0) {
			runVersion++;
			announceRuns(done, () => {
				runVersion++;
				void load(householdId);
			});
		}
		await load(householdId);
	}

	const run = (body: RunInput) => runAll([body]);

	async function acceptGroup(g: SuggestionGroup, ids: string[] | null, always: boolean) {
		const categoryId = chosenCategory(g, picks);
		if (!categoryId) return;
		if (ids && always) {
			// a `lines` run cannot create a rule: it is its own request
			const existing = await request(
				api.GET('/categorisation-rules', {
					params: { query: g.householdId ? { householdId: g.householdId } : {} }
				})
			);
			// the personal list also holds the Households' rules: only this set's decide
			const same = existing.ok
				? existing.data.filter((r) => (r.householdId ?? '') === (g.householdId ?? ''))
				: [];
			if (!hasMerchantRule(same, g.merchantKey, g.sign)) {
				const made = await createMerchantRule(groupRule(g, categoryId));
				if (!made.ok) {
					error = made.message;
					return;
				}
				toast.success(t('review.ruleCreated', { count: 1 }));
			}
		}
		return run(
			ids
				? {
						mode: 'lines',
						categoryId,
						transactionIds: ids,
						...(householdId ? { householdId } : {})
					}
				: {
						mode: 'groups',
						groups: [runGroup(g, categoryId, always)],
						...(householdId ? { householdId } : {})
					}
		);
	}

	// "Accept all" is `groups` runs over exactly the groups counted in the confirmation: not the skipped ones, with
	// the category picked in each dropdown, at most 100 groups a request
	const acceptAll = () =>
		runAll(
			chunk(acceptance, MAX_RUN_GROUPS).map((part) => ({
				mode: 'groups' as const,
				groups: part.map((a) => runGroup(a.group, a.categoryId)),
				...(householdId ? { householdId } : {})
			}))
		);
</script>

<svelte:head>
	<title>{pageTitle(t('review.title'))}</title>
</svelte:head>

<header class="mb-6 flex flex-wrap items-start justify-between gap-3">
	<div>
		<h1 class="text-3xl font-semibold tracking-tight">{t('review.title')}</h1>
		<p class="text-muted-foreground">{t('review.intro')}</p>
	</div>
	<div class="flex gap-2">
		<ReviewRuns version={runVersion} onundone={() => load(householdId)} />
		<Button variant="outline" href={resolve('/(app)/transactions')}>{t('nav.transactions')}</Button>
	</div>
</header>

<FormError message={error} />

{#if !households.loaded || suggestions === null}
	{#if !error}<p class="text-sm text-muted-foreground">{t('common.loading')}</p>{/if}
{:else}
	<div class="flex flex-col gap-4">
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Content class="flex flex-col gap-3">
				<p class="text-lg font-semibold" aria-live="polite">
					{t('review.counts', { count: suggestions.uncategorised })}
				</p>
				{#if suggestions.uncategorised === 0}
					<p class="text-sm text-muted-foreground">{t('review.empty')}</p>
				{:else}
					<p class="text-sm text-muted-foreground">
						{t('review.groups.count', { count: shown.length })}
					</p>
					<div class="flex flex-wrap items-center gap-2">
						{#if confirming}
							<span class="text-sm">
								{t('review.acceptAll.confirm', {
									lines: all.lines,
									groups: all.groups,
									percent: ACCEPT_THRESHOLD
								})}
							</span>
							<Button disabled={busy} onclick={acceptAll}>{t('review.confirm')}</Button>
							<Button variant="ghost" onclick={() => (confirming = false)}>
								{t('common.cancel')}
							</Button>
						{:else}
							<Button disabled={busy || all.groups === 0} onclick={() => (confirming = true)}>
								{t('review.acceptAll', { percent: ACCEPT_THRESHOLD })}
							</Button>
							{#if all.groups === 0}
								<span class="text-sm text-muted-foreground">
									{t('review.acceptAll.none', { percent: ACCEPT_THRESHOLD })}
								</span>
							{/if}
						{/if}
					</div>
				{/if}
			</Card.Content>
		</Card.Root>

		{#each shown as g (groupKey(g))}
			<!-- keyed on the count: a group that changed (lines categorised meanwhile) starts afresh -->
			{#key g.count}
				<ReviewGroup
					group={g}
					options={optionsOf(g)}
					bind:category={() => chosenCategory(g, picks), (v) => (picks[groupKey(g)] = v)}
					{busy}
					onaccept={(ids, always) => acceptGroup(g, ids, always)}
					onskip={() => skipped.add(groupKey(g))}
				/>
			{/key}
		{/each}

		{#if split.transfers.length > 0}
			<section class="space-y-3" aria-labelledby="review-transfers">
				<h2 id="review-transfers" class="text-lg font-semibold">{t('review.transfers.title')}</h2>
				<p class="text-sm text-muted-foreground">{t('review.transfers.hint')}</p>
				<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
					{#each split.transfers as g (groupKey(g))}
						<div class="flex items-center justify-between gap-3 px-5 py-3">
							<div class="flex min-w-0 flex-col gap-0.5">
								<span class="truncate font-medium">{g.merchant}</span>
								<span class="text-xs text-muted-foreground">
									{t('review.group.lines', { count: g.count })}
								</span>
							</div>
							<div class="flex shrink-0 items-center gap-3">
								<Badge variant="outline">{t('review.transfers.badge')}</Badge>
								{#each g.totals as total (total.currency)}
									<span class="tabular-nums">{formatMoney(minorOf(total), total.currency)}</span>
								{/each}
								{#if g.samples[0]}
									<Button
										variant="ghost"
										size="sm"
										href={resolve('/(app)/transactions/[transactionId]', {
											transactionId: g.samples[0].id
										})}
									>
										{t('review.transfers.open')}
									</Button>
								{/if}
							</div>
						</div>
					{/each}
				</Card.Root>
			</section>
		{/if}
	</div>
{/if}
