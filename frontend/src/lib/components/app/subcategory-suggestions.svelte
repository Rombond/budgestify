<script lang="ts">
	// Subcategories worth creating ("Cafés" in Restaurants): one tap creates it with its lines, another declines it.
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import HueIcon from '#lib/components/app/hue-icon.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { categoryLabel, optionLabel } from '#lib/ledger/categories.js';
	import { seedLook } from '#lib/ledger/category-look.js';
	import type { CategoryGroup } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { announceRun } from '#lib/ledger/runs.js';

	type Suggestion = components['schemas']['SubcategorySuggestion'];
	type Props = {
		householdId?: string;
		categories: CategoryGroup[];
		/** Bumped when lines changed elsewhere: the list is read again. */
		version: number;
		onchanged: () => void;
	};
	let { householdId, categories, version, onchanged }: Props = $props();

	let list = $state<Suggestion[]>([]);
	let error = $state('');
	let busy = $state(false);

	let seq = 0;
	async function load(scope: string | undefined) {
		const mine = ++seq;
		const res = await request(
			api.GET('/categorisation/subcategories', {
				params: { query: scope ? { householdId: scope } : {} }
			})
		);
		if (mine !== seq) return;
		// an extra, never a reason to show the page as broken
		list = res.ok ? res.data : [];
	}
	$effect(() => {
		void version;
		void load(householdId);
	});

	const nameOf = (s: Suggestion) => categoryLabel({ key: s.key, name: s.name, nameCustom: false });
	const groupOf = (s: Suggestion) =>
		categories.find((c) => (c.householdId ?? '') === (s.householdId ?? ''));
	const parentOf = (s: Suggestion) => {
		const parent = groupOf(s)?.options.find((o) => o.id === s.parentId);
		return parent ? optionLabel(parent) : '';
	};

	async function answer(s: Suggestion, accept: boolean) {
		busy = true;
		error = '';
		const res = await request(
			api.POST('/categorisation/subcategories', {
				body: { key: s.key, accept, ...(s.householdId ? { householdId: s.householdId } : {}) }
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		list = list.filter((x) => x !== s);
		if (accept) {
			announceRun(res.data, onchanged);
			onchanged();
		}
	}
</script>

{#if list.length > 0}
	<section class="space-y-3" aria-labelledby="subcategories-title">
		<h2 id="subcategories-title" class="text-lg font-semibold">{t('review.sub.title')}</h2>
		<p class="text-sm text-muted-foreground">{t('review.sub.hint')}</p>
		<FormError message={error} />
		<Card.Root class="gap-0 divide-y overflow-hidden py-0">
			{#each list as s (`${s.householdId ?? ''}/${s.key}`)}
				{@const look = seedLook(s.key)}
				<div class="flex flex-wrap items-center gap-3 px-4 py-3">
					<HueIcon icon={look.icon} hue={look.hue} />
					<div class="min-w-0 flex-1 basis-48">
						<p class="font-medium">
							{parentOf(s) ? `${parentOf(s)} › ` : ''}{nameOf(s)}
						</p>
						<p class="text-xs text-muted-foreground">
							{t('review.group.lines', { count: s.count })}
							{#each s.totals as total (total.currency)}
								· {formatMoney(minorOf(total), total.currency)}
							{/each}
							{#if !householdId && s.householdId && groupOf(s)}· {groupOf(s)?.label}{/if}
						</p>
						<p class="truncate text-xs text-muted-foreground">{s.merchants.join(', ')}</p>
					</div>
					<div class="flex gap-2">
						<Button
							size="sm"
							disabled={busy}
							aria-label={t('review.sub.createLabel', { name: nameOf(s) })}
							onclick={() => answer(s, true)}
						>
							{t('review.sub.create')}
						</Button>
						<Button
							size="sm"
							variant="ghost"
							disabled={busy}
							aria-label={t('review.sub.declineLabel', { name: nameOf(s) })}
							onclick={() => answer(s, false)}
						>
							{t('review.sub.decline')}
						</Button>
					</div>
				</div>
			{/each}
		</Card.Root>
	</section>
{/if}
