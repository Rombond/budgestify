<script lang="ts">
	import { SvelteSet } from 'svelte/reactivity';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { optionLabel, type CategoryOption } from '#lib/ledger/categories.js';
	import { SELECT_CLASS, type Transaction } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { similarLines, tickedIds, type SuggestionGroup } from '#lib/ledger/review.js';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import ChevronUpIcon from '@lucide/svelte/icons/chevron-up';

	/**
	 * One Merchant group of the review screen: what it is, the best suggestion, a category picker (preselected),
	 * accept and skip, and the lines of the group to untick before accepting.
	 */
	let {
		group,
		options,
		category = $bindable(''),
		busy,
		onaccept,
		onskip
	}: {
		group: SuggestionGroup;
		/** The categories of the group's set (a Household's, or the personal ones). */
		options: CategoryOption[];
		category: string;
		busy: boolean;
		/** `ids` is set when some lines were unticked: only those are categorised. `always`: also create a rule. */
		onaccept: (ids: string[] | null, always: boolean) => void;
		onskip: () => void;
	} = $props();

	const LIST_LIMIT = 200;

	let expanded = $state(false);
	let always = $state(false);
	let lines = $state<Transaction[] | null>(null);
	let loadError = $state('');
	const unticked = new SvelteSet<string>();

	const pickId = $derived(`pick-${group.householdId ?? ''}-${group.merchantKey}-${group.sign}`);
	const suggestion = $derived(group.suggestion);
	const income = $derived(group.sign === 'in');

	async function toggle() {
		expanded = !expanded;
		if (!expanded || lines) return;
		loadError = '';
		const res = await request(
			api.GET('/transactions', {
				params: {
					query: {
						merchantKey: group.merchantKey,
						uncategorised: true,
						limit: LIST_LIMIT,
						...(group.householdId ? { householdId: group.householdId } : {})
					}
				}
			})
		);
		if (!res.ok) {
			loadError = res.message;
			return;
		}
		// the group is one sign and one category set; a personal view also lists the Households' lines
		lines = similarLines(res.data.transactions, {
			id: '',
			householdId: group.householdId,
			amount: { minor: income ? '1' : '-1' }
		});
	}

	function accept() {
		const ids = lines
			? tickedIds(
					lines.map((l) => l.id),
					unticked
				)
			: null;
		onaccept(ids, always);
	}

	const nothingTicked = $derived(!!lines && lines.length > 0 && unticked.size === lines.length);
</script>

<Card.Root class="gap-3 rounded-2xl border-none shadow-sm">
	<Card.Content class="flex flex-col gap-3">
		<div class="flex flex-wrap items-start justify-between gap-3">
			<div class="flex min-w-0 flex-col gap-0.5">
				<h3 class="truncate font-medium">{group.merchant}</h3>
				<p class="text-xs text-muted-foreground">
					{t('review.group.lines', { count: group.count })}
					·
					{group.from === group.to
						? formatDate(group.from + 'T00:00:00')
						: t('review.group.range', {
								from: formatDate(group.from + 'T00:00:00'),
								to: formatDate(group.to + 'T00:00:00')
							})}
				</p>
			</div>
			<div class="flex flex-col items-end gap-0.5 text-right tabular-nums">
				{#each group.totals as total (total.currency)}
					<span class={['font-medium', income && 'text-emerald-600 dark:text-emerald-400']}>
						{formatMoney(minorOf(total), total.currency)}
					</span>
				{/each}
			</div>
		</div>

		{#if group.samples.length > 0}
			<ul class="flex flex-col gap-0.5 text-xs text-muted-foreground">
				{#each group.samples as s (s.id)}
					<li class="flex justify-between gap-2">
						<span class="truncate">{s.description || t('tx.noDescription')}</span>
						<span class="shrink-0 tabular-nums">{formatDate(s.date + 'T00:00:00')}</span>
					</li>
				{/each}
			</ul>
		{/if}

		<div class="flex flex-wrap items-center gap-2">
			<label class="sr-only" for={pickId}>
				{t('review.pickLabel', { merchant: group.merchant })}
			</label>
			<select
				id={pickId}
				class={[SELECT_CLASS, 'sm:max-w-64']}
				bind:value={category}
				disabled={busy}
			>
				<option value="">{t('review.pick')}</option>
				{#each options as c (c.id)}
					<option value={c.id}>{'  '.repeat(c.depth)}{optionLabel(c)}</option>
				{/each}
			</select>
			{#if suggestion}
				<Badge variant="secondary">{t(`review.source.${suggestion.source}`)}</Badge>
				<Badge variant="outline">
					{t('review.confidence', { percent: suggestion.confidence })}
				</Badge>
			{:else}
				<Badge variant="outline">{t('review.noSuggestion')}</Badge>
			{/if}
		</div>

		<label class="flex items-center gap-2 text-sm">
			<input type="checkbox" bind:checked={always} disabled={busy} />
			{t('review.always')}
		</label>

		<div class="flex flex-wrap items-center gap-2">
			<Button disabled={busy || !category || nothingTicked} onclick={accept}>
				{t('review.accept')}
			</Button>
			<Button variant="outline" disabled={busy} onclick={onskip}>{t('review.skip')}</Button>
			<Button
				variant="ghost"
				class="ml-auto text-muted-foreground"
				aria-expanded={expanded}
				aria-controls={`${pickId}-lines`}
				onclick={toggle}
			>
				{expanded ? t('review.collapse') : t('review.expand')}
				{#if expanded}<ChevronUpIcon aria-hidden="true" />{:else}<ChevronDownIcon
						aria-hidden="true"
					/>{/if}
			</Button>
		</div>

		<div id={`${pickId}-lines`} class="contents">
			{#if expanded}
				<FormError message={loadError} />
				{#if lines === null && !loadError}
					<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
				{:else if lines}
					<ul class="flex flex-col divide-y rounded-lg border">
						{#each lines as l (l.id)}
							{@const m = minorOf(l.amount)}
							<li>
								<label class="flex items-center gap-3 px-3 py-2 text-sm">
									<input
										type="checkbox"
										checked={!unticked.has(l.id)}
										onchange={(e) =>
											e.currentTarget.checked ? unticked.delete(l.id) : unticked.add(l.id)}
									/>
									<span class="min-w-0 flex-1 truncate">
										{l.description || t('tx.noDescription')}
									</span>
									<span class="shrink-0 text-xs text-muted-foreground">
										{formatDate(l.date + 'T00:00:00')}
									</span>
									<span class="shrink-0 tabular-nums">{formatMoney(m, l.amount.currency)}</span>
								</label>
							</li>
						{/each}
					</ul>
					{#if group.count > lines.length}
						<p class="text-xs text-muted-foreground">
							{t('review.group.showing', { count: lines.length })}
						</p>
					{/if}
				{/if}
			{/if}
		</div>
	</Card.Content>
</Card.Root>
