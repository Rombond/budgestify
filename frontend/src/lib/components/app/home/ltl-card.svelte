<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ForecastTotals } from '#lib/budget/scenario.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { loadPending, pendingSpending, type PendingLine } from '#lib/ledger/pending.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import type { components } from '#lib/api/schema.js';
	import LtlCurrencies from '#lib/components/app/ltl-currencies.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import HouseScene from './house-scene.svelte';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import HourglassIcon from '@lucide/svelte/icons/hourglass';
	import HouseIcon from '@lucide/svelte/icons/house';
	import UserIcon from '@lucide/svelte/icons/user';

	/** The month's Left to live of a scope, a hero figure in its Reference currency (a charge is spread only when set aside). */
	let { householdId, month }: { householdId?: string; month: string } = $props();

	// the personal view counts the User's part of the Shared costs; `own` is the same without it
	let totals = $state<ForecastTotals[] | null>(null);
	let own = $state<ForecastTotals[]>([]);
	let parts = $state<components['schemas']['HouseholdPart'][]>([]);
	let data = $state<components['schemas']['LeftToLive'] | null>(null);
	let error = $state('');
	let pending = $state<PendingLine[]>([]);

	const householdName = (id: string) =>
		[...households.list, ...households.archived].find((h) => h.id === id)?.name ?? '';

	$effect(() => {
		const query = { month, ...(householdId ? { householdId } : {}) };
		let stale = false;
		totals = null;
		data = null;
		pending = [];
		void loadPending(householdId ? { householdId } : {}).then((list) => {
			if (!stale) pending = list.filter((l) => l.date.startsWith(month));
		});
		error = '';
		void request(api.GET('/budget/left-to-live', { params: { query } })).then((res) => {
			if (stale) return;
			if (res.ok) {
				data = res.data;
				own = res.data.totals;
				parts = res.data.parts ?? [];
				totals = res.data.together ?? own;
			} else error = res.message;
		});
		return () => {
			stale = true;
		};
	});
</script>

{#snippet figure(Icon: typeof UserIcon, name: string, amount: string)}
	<div class="flex items-center gap-2">
		<Icon class="size-4.5 shrink-0 text-(--quiet)" aria-hidden="true" />
		<dt class="text-(--quiet)">{name}</dt>
		<dd class="font-semibold">{amount}</dd>
	</div>
{/snippet}

<section
	class="hero @container relative isolate overflow-hidden rounded-xl"
	aria-labelledby="home-ltl"
>
	<!-- beside the figures when there is room, under them otherwise -->
	<div class="absolute inset-0 -z-10 hidden @3xl:block"><HouseScene /></div>
	<div class="absolute inset-x-0 bottom-0 -z-10 h-54 @3xl:hidden"><HouseScene compact /></div>
	<div class="flex min-h-66 flex-col gap-3 p-5 pb-50 @3xl:p-7 @3xl:pb-7">
		<div class="flex items-center justify-between gap-2">
			<h2 id="home-ltl" class="text-lg font-semibold">{t('home.ltl.heading')}</h2>
			<Button
				variant="ghost"
				size="sm"
				class="shrink-0 text-(--quiet) hover:bg-transparent hover:text-inherit hover:underline dark:hover:bg-transparent"
				href={`${resolve('/(app)/budget')}?month=${month}`}
				aria-describedby="home-ltl"
			>
				{t('home.seeAll')}<ChevronRightIcon aria-hidden="true" />
			</Button>
		</div>
		{#if error}
			<div class="max-w-md rounded-lg bg-card text-card-foreground">
				<FormError message={error} />
			</div>
		{:else if totals === null}
			<p class="text-sm text-(--quiet)">{t('common.loading')}</p>
		{:else if totals.length === 0}
			<p class="max-w-md text-sm">{t('home.ltl.empty')}</p>
			<Button class="self-start" href={resolve('/(app)/recurring/new')}>
				{t('home.ltl.addPlan')}
			</Button>
		{:else}
			<div class="flex max-w-3xl flex-wrap gap-x-12 gap-y-5">
				{#each totals as tot (tot.currency)}
					{@const left = minorOf(tot.leftToLive)}
					{@const waiting = minorOf(pendingSpending(pending, tot.currency))}
					{@const mine = own.find((o) => o.currency === tot.currency)}
					<div class="flex flex-col gap-2">
						<p class="text-sm text-(--quiet)">{t('home.ltl.label', { currency: tot.currency })}</p>
						<p
							class={[
								'text-5xl font-bold tracking-tight tabular-nums @3xl:text-6xl',
								left < 0n && 'negative'
							]}
						>
							{formatMoney(left, tot.currency)}
						</p>
						<dl
							class="flex flex-col gap-x-7 gap-y-2 text-sm tabular-nums @3xl:flex-row @3xl:flex-wrap"
						>
							{#if parts.length > 0}
								{@render figure(
									UserIcon,
									t('home.ltl.own'),
									formatMoney(mine ? minorOf(mine.leftToLive) : 0n, tot.currency)
								)}
								{#each parts as p (p.householdId)}
									{@const part = p.totals.find((x) => x.currency === tot.currency)}
									{#if part}
										{@render figure(
											HouseIcon,
											t('home.ltl.part', { household: householdName(p.householdId) }),
											formatMoney(minorOf(part.leftToLive), tot.currency)
										)}
									{/if}
								{/each}
							{/if}
							{#if waiting > 0n}
								{@render figure(
									HourglassIcon,
									t('home.ltl.pendingShort'),
									formatMoney(waiting, tot.currency)
								)}
							{/if}
						</dl>
					</div>
				{/each}
			</div>
			{#if parts.some((p) => p.unresolved > 0)}
				<p class="max-w-xl text-xs text-(--quiet)">
					{t('home.ltl.unresolved', { count: parts.reduce((n, p) => n + p.unresolved, 0) })}
				</p>
			{/if}
		{/if}
		{#if data}<LtlCurrencies {data} class="max-w-xl text-sm text-(--quiet)" />{/if}
	</div>
</section>

<style>
	.hero {
		--quiet: #3b5040;
		background: #f6cf9c;
		color: #17301f;
	}
	:global(.dark) .hero {
		--quiet: #b9d6c6;
		background: #0d2a1f;
		color: #fff;
	}
	.negative {
		color: #8f2415;
	}
	:global(.dark) .negative {
		color: #ffb29e;
	}
</style>
