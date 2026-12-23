<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import HueIcon from '#lib/components/app/hue-icon.svelte';
	import HomeCard from './home-card.svelte';

	import TagsIcon from '@lucide/svelte/icons/tags';

	/** How many Transactions of a scope wait for a category, with a way into the review screen. */
	let { householdId }: { householdId?: string } = $props();

	let count = $state<number | null>(null);
	let error = $state('');

	$effect(() => {
		const query = { countOnly: true, ...(householdId ? { householdId } : {}) };
		let stale = false;
		count = null;
		error = '';
		void request(api.GET('/categorisation/suggestions', { params: { query } })).then((res) => {
			if (stale) return;
			if (res.ok) count = res.data.uncategorised;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<HomeCard
	id="home-review"
	title={t('home.review.heading')}
	href={resolve('/(app)/transactions/review')}
	loading={count === null}
	{error}
>
	{#if count === 0}
		<p class="text-sm text-muted-foreground">{t('home.review.empty')}</p>
	{:else}
		<div class="flex flex-wrap items-center gap-3">
			<HueIcon icon={TagsIcon} hue="green" />
			<p class="min-w-36 flex-1 text-base font-semibold tabular-nums">
				{t('home.review.count', { count: count ?? 0 })}
			</p>
			<Button variant="secondary" href={resolve('/(app)/transactions/review')}>
				{t('home.review.cta')}
			</Button>
		</div>
	{/if}
</HomeCard>
