<script lang="ts">
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { SvelteSet } from 'svelte/reactivity';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import ReviewRow from '#lib/components/app/review-row.svelte';
	import ReviewRuns from '#lib/components/app/review-runs.svelte';
	import SubcategorySuggestions from '#lib/components/app/subcategory-suggestions.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS, loadCategoryGroups, type CategoryGroup } from '#lib/ledger/data.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import {
		DEFAULT_SELECT_THRESHOLD,
		MAX_RUN_GROUPS,
		SELECT_THRESHOLDS,
		acceptCount,
		acceptSelection,
		chosenCategory,
		chunk,
		groupKey,
		keysAtLeast,
		runGroup,
		sortByCount,
		splitGroups,
		type SuggestionGroup
	} from '#lib/ledger/review.js';
	import { announceRuns, createRun, type RunInput, type RunResult } from '#lib/ledger/runs.js';

	let suggestions = $state<{ uncategorised: number; groups: SuggestionGroup[] } | null>(null);
	let categories = $state<CategoryGroup[]>([]);
	let picks = $state<Record<string, string>>({});
	// the rows ticked (this visit only: nothing is stored)
	const selected = new SvelteSet<string>();
	let threshold = $state<number>(DEFAULT_SELECT_THRESHOLD);
	// "Accept selection" also creates the rule "this Merchant goes there"
	let always = $state(false);
	let error = $state('');
	let busy = $state(false);
	// bumped after each run, to reload the drawer's list
	let runVersion = $state(0);
	// bumped when a category was created outside the rows, to reload the pickers
	let treeVersion = $state(0);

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
		selected.clear();
		void load(scope);
	});

	// the category trees the groups may use: the Household's, or the personal one and every Household's
	$effect(() => {
		if (!households.loaded) return;
		void treeVersion;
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
	const shown = $derived(sortByCount(split.review));
	// what "Accept selection" takes: the count and the runs both come from this list
	const acceptance = $derived(acceptSelection(shown, picks, selected));
	const lineCount = $derived(acceptCount(acceptance).lines);
	const allSelected = $derived(shown.length > 0 && shown.every((g) => selected.has(groupKey(g))));
	const someSelected = $derived(shown.some((g) => selected.has(groupKey(g))));

	function toggleAll(on: boolean) {
		selected.clear();
		if (on) for (const g of shown) selected.add(groupKey(g));
	}

	// the helper replaces the selection with every Merchant whose suggestion reaches the level
	function selectConfident() {
		selected.clear();
		for (const k of keysAtLeast(shown, threshold)) selected.add(k);
	}

	// one or more requests (a long list is cut in pieces), then one toast with Undo for all of them
	async function runAll(bodies: RunInput[]) {
		busy = true;
		error = '';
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
			// a new start: the rows come back unticked, after an Undo too
			selected.clear();
			always = false;
			runVersion++;
			announceRuns(done, () => {
				runVersion++;
				void load(householdId);
			});
		}
		await load(householdId);
	}

	const ticked = $derived(shown.filter((g) => selected.has(groupKey(g))));

	/** Takes Merchants off the review, or brings them back; the toast undoes it. */
	async function ignore(groups: SuggestionGroup[], ignored: boolean) {
		busy = true;
		error = '';
		const merchants = groups.map((g) => ({
			merchantKey: g.merchantKey,
			sign: g.sign,
			...(g.householdId ? { householdId: g.householdId } : {})
		}));
		const res = await request(api.PUT('/categorisation/ignored', { body: { merchants, ignored } }));
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		for (const g of groups) selected.delete(groupKey(g));
		if (ignored)
			toast.success(t('review.ignored.done', { count: groups.length }), {
				action: { label: t('review.undo'), onClick: () => void ignore(groups, false) }
			});
		await load(householdId);
	}

	// `groups` runs over exactly the selected rows, with the category picked in each, at most 100 groups a request
	const acceptSelected = () =>
		runAll(
			chunk(acceptance, MAX_RUN_GROUPS).map((part) => ({
				mode: 'groups' as const,
				groups: part.map((a) => runGroup(a.group, a.categoryId, always)),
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
		<Card.Root>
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
					<div class="flex flex-wrap items-center gap-x-4 gap-y-2">
						<Button disabled={busy || acceptance.length === 0} onclick={acceptSelected}>
							{t('review.acceptSelection', { count: acceptance.length })}
						</Button>
						<Button
							variant="outline"
							disabled={busy || ticked.length === 0}
							onclick={() => ignore(ticked, true)}
						>
							{t('review.ignoreSelection', { count: ticked.length })}
						</Button>
						<label class="flex items-center gap-2 text-sm">
							<input type="checkbox" bind:checked={always} disabled={busy} />
							{t('review.always')}
						</label>
						<div class="flex items-center gap-2 text-sm">
							<Button
								variant="outline"
								size="sm"
								disabled={busy || keysAtLeast(shown, threshold).length === 0}
								onclick={selectConfident}
							>
								{t('review.selectConfident')}
							</Button>
							<label class="sr-only" for="review-threshold">{t('review.threshold')}</label>
							<select
								id="review-threshold"
								class={[SELECT_CLASS, 'h-8 w-20']}
								bind:value={threshold}
							>
								{#each SELECT_THRESHOLDS as n (n)}
									<option value={n}>≥ {n}%</option>
								{/each}
							</select>
						</div>
					</div>
					{#if acceptance.length > 0}
						<p class="text-xs text-muted-foreground">
							{t('review.selection', { groups: acceptance.length, lines: lineCount })}
						</p>
					{/if}
				{/if}
			</Card.Content>
		</Card.Root>

		{#if shown.length > 0}
			<Card.Root class="gap-0 overflow-hidden py-0">
				<div class="flex items-center gap-3 border-b bg-muted/40 px-3 py-2 text-sm">
					<input
						type="checkbox"
						class="size-4"
						checked={allSelected}
						indeterminate={someSelected && !allSelected}
						disabled={busy}
						onchange={(e) => toggleAll(e.currentTarget.checked)}
						aria-label={t('review.selectAll')}
					/>
					<span class="text-muted-foreground">
						{t('review.selectedCount', {
							count: shown.filter((g) => selected.has(groupKey(g))).length
						})}
					</span>
				</div>
				<ul class="divide-y">
					{#each shown as g (groupKey(g))}
						<!-- keyed on the count: a group that changed (lines categorised meanwhile) starts afresh -->
						{#key g.count}
							<ReviewRow
								group={g}
								options={optionsOf(g)}
								bind:category={() => chosenCategory(g, picks), (v) => (picks[groupKey(g)] = v)}
								bind:selected={
									() => selected.has(groupKey(g)),
									(v) => (v ? selected.add(groupKey(g)) : selected.delete(groupKey(g)))
								}
								{busy}
								oncreated={(options) =>
									(categories = categories.map((c) =>
										(c.householdId ?? '') === (g.householdId ?? '') ? { ...c, options } : c
									))}
							/>
						{/key}
					{/each}
				</ul>
			</Card.Root>
		{/if}

		<SubcategorySuggestions
			{householdId}
			{categories}
			version={runVersion}
			onchanged={() => {
				runVersion++;
				treeVersion++;
				void load(householdId);
			}}
		/>

		{#if split.transfers.length > 0}
			<section class="space-y-3" aria-labelledby="review-transfers">
				<h2 id="review-transfers" class="text-lg font-semibold">{t('review.transfers.title')}</h2>
				<p class="text-sm text-muted-foreground">{t('review.transfers.hint')}</p>
				<Card.Root class="gap-0 divide-y overflow-hidden py-0">
					{#each split.transfers as g (groupKey(g))}
						<div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 px-5 py-3">
							<div class="flex min-w-0 flex-[1_1_12rem] flex-col gap-0.5">
								<span class="truncate font-medium">{g.merchant}</span>
								<span class="text-xs text-muted-foreground">
									{t('review.group.lines', { count: g.count })}
								</span>
							</div>
							<div class="flex shrink-0 items-center gap-3">
								{#each g.totals as total (total.currency)}
									<span class="tabular-nums">{formatMoney(minorOf(total), total.currency)}</span>
								{/each}
								{#if g.samples[0]}
									<Button
										variant="ghost"
										size="sm"
										href={`${resolve('/(app)/transactions/[transactionId]', {
											transactionId: g.samples[0].id
										})}?link`}
									>
										{t('review.transfers.open')}
									</Button>
								{/if}
								<Button
									variant="ghost"
									size="sm"
									disabled={busy}
									aria-label={t('review.ignoreLabel', { merchant: g.merchant })}
									onclick={() => ignore([g], true)}
								>
									{t('review.ignore')}
								</Button>
							</div>
						</div>
					{/each}
				</Card.Root>
			</section>
		{/if}

		{#if split.ignored.length > 0}
			<details class="space-y-3">
				<summary class="cursor-pointer text-lg font-semibold">
					{t('review.ignored.title', { count: split.ignored.length })}
				</summary>
				<p class="text-sm text-muted-foreground">{t('review.ignored.hint')}</p>
				<Card.Root class="gap-0 divide-y overflow-hidden py-0">
					{#each split.ignored as g (`${groupKey(g)}|${g.possibleTransfer}`)}
						<div class="flex items-center justify-between gap-3 px-5 py-3">
							<div class="flex min-w-0 flex-col gap-0.5">
								<span class="truncate font-medium">{g.merchant}</span>
								<span class="text-xs text-muted-foreground">
									{t('review.group.lines', { count: g.count })}
								</span>
							</div>
							<Button
								variant="outline"
								size="sm"
								disabled={busy}
								aria-label={t('review.ignored.restoreLabel', { merchant: g.merchant })}
								onclick={() => ignore([g], false)}
							>
								{t('review.ignored.restore')}
							</Button>
						</div>
					{/each}
				</Card.Root>
			</details>
		{/if}
	</div>
{/if}
