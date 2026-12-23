<script lang="ts">
	import { api } from '#lib/api/client.js';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import CategorySelect from '#lib/components/app/category-select.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { CategoryOption } from '#lib/ledger/categories.js';
	import type { Transaction } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { similarLines, type SuggestionGroup } from '#lib/ledger/review.js';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	/**
	 * One Merchant group of the review list, on a dense row: select box, Merchant, line count, total, date range,
	 * category picker (preselected with the suggestion) and its confidence. Expanding shows the group's lines.
	 */
	let {
		group,
		options,
		category = $bindable(''),
		selected = $bindable(false),
		busy,
		oncreated
	}: {
		group: SuggestionGroup;
		/** The categories of the group's set (a Household's, or the personal ones). */
		options: CategoryOption[];
		category: string;
		selected: boolean;
		busy: boolean;
		/** The set with a category created from this row. */
		oncreated?: (options: CategoryOption[]) => void;
	} = $props();

	const LIST_LIMIT = 200;

	let expanded = $state(false);
	let lines = $state<Transaction[] | null>(null);
	let loadError = $state('');

	const id = $derived(`row-${group.householdId ?? ''}-${group.merchantKey}-${group.sign}`);
	const suggestion = $derived(group.suggestion);
	const income = $derived(group.sign === 'in');
	const dates = $derived(
		group.from === group.to
			? formatDate(group.from + 'T00:00:00')
			: t('review.group.range', {
					from: formatDate(group.from + 'T00:00:00'),
					to: formatDate(group.to + 'T00:00:00')
				})
	);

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
</script>

<li class="px-3 py-2">
	<div class="flex flex-wrap items-center gap-x-3 gap-y-2 sm:flex-nowrap">
		<input
			type="checkbox"
			class="size-4 shrink-0"
			bind:checked={selected}
			disabled={busy}
			aria-label={t('review.selectRow', { merchant: group.merchant })}
		/>
		<button
			type="button"
			class="flex min-w-0 flex-1 items-center gap-1.5 text-left sm:basis-1/3"
			aria-expanded={expanded}
			aria-controls={`${id}-lines`}
			onclick={toggle}
		>
			{#if expanded}<ChevronDownIcon
					class="size-4 shrink-0"
					aria-hidden="true"
				/>{:else}<ChevronRightIcon class="size-4 shrink-0" aria-hidden="true" />{/if}
			<CategoryIcon categoryId={category} size="sm" />
			<span class="ml-1.5 flex min-w-0 flex-col">
				<span class="truncate font-medium">{group.merchant}</span>
				<span class="truncate text-xs text-muted-foreground">
					{t('review.group.lines', { count: group.count })} · {dates}
				</span>
			</span>
		</button>
		<div
			class="flex shrink-0 flex-col items-end text-right text-sm tabular-nums sm:order-last sm:w-28"
		>
			{#each group.totals as total (total.currency)}
				<span class={['font-medium', income && 'text-positive']}>
					{formatMoney(minorOf(total), total.currency)}
				</span>
			{/each}
		</div>
		<div class="flex w-full min-w-0 items-center gap-2 sm:w-auto sm:flex-1">
			<label class="sr-only" for={`${id}-pick`}>
				{t('review.pickLabel', { merchant: group.merchant })}
			</label>
			<div class="flex min-w-0 flex-1 flex-col gap-2">
				<CategorySelect
					id={`${id}-pick`}
					bind:value={category}
					{options}
					householdId={group.householdId}
					empty={t('review.pick')}
					disabled={busy}
					{oncreated}
				/>
			</div>
			{#if suggestion}
				<Badge variant="outline" class="shrink-0" title={t(`review.source.${suggestion.source}`)}>
					{t('review.confidence', { percent: suggestion.confidence })}
				</Badge>
			{:else}
				<Badge variant="outline" class="shrink-0">{t('review.noSuggestion')}</Badge>
			{/if}
		</div>
	</div>

	<div id={`${id}-lines`} class="contents">
		{#if expanded}
			<div class="mt-2 pl-7">
				<FormError message={loadError} />
				{#if lines === null && !loadError}
					<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
				{:else if lines}
					<ul class="flex flex-col divide-y rounded-lg border">
						{#each lines as l (l.id)}
							<li class="flex items-center gap-3 px-3 py-1.5 text-sm">
								<span class="min-w-0 flex-1 truncate">
									{l.description || t('tx.noDescription')}
								</span>
								<span class="shrink-0 text-xs text-muted-foreground">
									{formatDate(l.date + 'T00:00:00')}
								</span>
								<span class="shrink-0 tabular-nums">
									{formatMoney(minorOf(l.amount), l.amount.currency)}
								</span>
							</li>
						{/each}
					</ul>
					{#if group.count > lines.length}
						<p class="mt-1 text-xs text-muted-foreground">
							{t('review.group.showing', { count: lines.length })}
						</p>
					{/if}
				{/if}
			</div>
		{/if}
	</div>
</li>
