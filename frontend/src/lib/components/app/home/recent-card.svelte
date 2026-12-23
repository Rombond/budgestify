<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { HOME_LIMIT } from '#lib/home/dashboard.js';
	import type { Transaction } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import HomeCard from './home-card.svelte';

	/** The latest lines of a scope (a Household's, or every visible line in the personal view). */
	let { householdId }: { householdId?: string } = $props();

	let lines = $state<Transaction[] | null>(null);
	let error = $state('');

	$effect(() => {
		const query = { limit: HOME_LIMIT, ...(householdId ? { householdId } : {}) };
		let stale = false;
		lines = null;
		error = '';
		void request(api.GET('/transactions', { params: { query } })).then((res) => {
			if (stale) return;
			if (res.ok) lines = res.data.transactions.slice(0, HOME_LIMIT);
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

<HomeCard
	id="home-recent"
	title={t('home.recent.heading')}
	href={resolve('/(app)/transactions')}
	loading={lines === null}
	{error}
>
	{#if lines && lines.length === 0}
		<p class="text-sm text-muted-foreground">{t('home.recent.empty')}</p>
	{:else if lines}
		<ul class="flex flex-col">
			{#each lines as tx (tx.id)}
				{@const minor = minorOf(tx.amount)}
				<li>
					<a
						href={resolve('/(app)/transactions/[transactionId]', { transactionId: tx.id })}
						class="-mx-2 flex items-center gap-3 rounded-lg px-2 py-2 hover:bg-muted/50"
					>
						<CategoryIcon categoryId={tx.categoryId} />
						<span class="flex min-w-0 flex-1 flex-col">
							<span class="truncate font-medium">{tx.description || t('tx.noDescription')}</span>
							<span class="text-sm text-muted-foreground">
								{formatDate(`${tx.date}T00:00:00`)}
							</span>
						</span>
						<span class={['shrink-0 font-medium tabular-nums', minor > 0n && 'text-positive']}>
							{formatMoney(minor, tx.amount.currency)}
						</span>
					</a>
				</li>
			{/each}
		</ul>
	{/if}
</HomeCard>
