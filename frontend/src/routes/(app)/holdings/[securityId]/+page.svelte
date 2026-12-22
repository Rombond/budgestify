<script lang="ts">
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import PriceChart from '#lib/components/app/price-chart.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { decimalSeparator, formatDate, formatMoney } from '#lib/i18n/format.js';
	import { i18n, pageTitle, t, type Key } from '#lib/i18n/index.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { minorDigits, minorOf, type Money } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { formatRatio, isNegative, localeDecimal } from '#lib/portfolio/format.js';
	import {
		inTrading,
		tradingDayChange,
		tradingRate,
		tradingSeries
	} from '#lib/portfolio/trading.js';
	import { inRange, periodReturn, RANGES, type RangeKey } from '#lib/portfolio/range.js';
	import type { components } from '#lib/api/schema.js';
	import type { PageProps } from './$types';

	type Holding = components['schemas']['HoldingDetail'];
	type Price = components['schemas']['SecurityPrice'];

	let { params }: PageProps = $props();

	/** How often, and how far apart, a backfill answered `pending` is asked again (about 45 s in all). */
	const BACKFILL_ATTEMPTS = 10;
	const BACKFILL_RETRY_MS = 5000;

	let holding = $state<Holding | null>(null);
	let prices = $state<Price[]>([]);
	let error = $state('');
	let range = $state<RangeKey>('1y');
	let backfilling = $state(false);
	let backfillNote = $state('');

	// ?account=<id> narrows the page to one Account (the link from an Account's Positions); without it the page
	// covers the personal Accounts, or the joint ones of the selected Household
	const accountId = $derived(page.url.searchParams.get('account') ?? '');
	const household = $derived(households.selected);
	const decimal = decimalSeparator();

	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	const tone = (m: Money | undefined) =>
		!m ? '' : minorOf(m) < 0n ? 'text-destructive' : 'text-emerald-600 dark:text-emerald-400';
	const ratioTone = (r: string | undefined | number) =>
		Number(r ?? 0) < 0 ? 'text-destructive' : 'text-emerald-600 dark:text-emerald-400';
	const unit = (value: string, currency: string) => {
		const digits = minorDigits(currency) ?? 2;
		return new Intl.NumberFormat(i18n.tag, {
			style: 'currency',
			currency,
			minimumFractionDigits: digits,
			maximumFractionDigits: Math.max(digits, 4)
		}).format(Number(value));
	};
	const day = (d: string) => formatDate(`${d}T00:00:00`);
	const percent = (r: number) =>
		new Intl.NumberFormat(i18n.tag, {
			style: 'percent',
			minimumFractionDigits: 2,
			maximumFractionDigits: 2,
			signDisplay: 'exceptZero'
		}).format(r);

	async function loadPrices(id: string, isStale: () => boolean) {
		const res = await request(
			api.GET('/securities/{securityId}/prices', { params: { path: { securityId: id } } })
		);
		if (!isStale() && res.ok) prices = res.data;
	}

	async function loadHolding(id: string, isStale: () => boolean) {
		const query = accountId ? { accountId } : household ? { householdId: household.id } : {};
		const res = await request(
			api.GET('/holdings/{securityId}', { params: { path: { securityId: id }, query } })
		);
		if (isStale()) return null;
		if (!res.ok) {
			error = res.message;
			return null;
		}
		holding = res.data;
		return res.data;
	}

	$effect(() => {
		const id = params.securityId;
		if (!households.loaded) return;
		let stale = false;
		const isStale = () => stale;
		holding = null;
		prices = [];
		error = '';
		backfillNote = '';
		void (async () => {
			const h = await loadHolding(id, isStale);
			if (!h) return;
			await loadPrices(id, isStale);
			// the provider's history is fetched once, the first time the page is opened
			if (h.priceProvider && !h.pricesBackfilled) {
				backfilling = true;
				let status = '';
				// pending: it is being fetched already (another tab, the server's job) or the server is busy: ask again
				for (let attempt = 0; attempt < BACKFILL_ATTEMPTS; attempt++) {
					if (attempt > 0) await new Promise((r) => setTimeout(r, BACKFILL_RETRY_MS));
					if (stale) return;
					const res = await request(
						api.POST('/securities/{securityId}/prices/backfill', {
							params: { path: { securityId: id } }
						})
					);
					if (stale) return;
					status = res.ok ? res.data.status : '';
					if (status !== 'pending') break;
				}
				backfilling = false;
				if (status === 'ready') {
					await Promise.all([loadPrices(id, isStale), loadHolding(id, isStale)]);
				} else if (status === 'unavailable' || status === 'pending') {
					backfillNote = t('holding.history.unavailable');
				}
			}
		})();
		return () => {
			stale = true;
			backfilling = false;
		};
	});

	const today = $derived(holding?.asOf ?? '');
	// a Security traded in another currency (a US share held in CAD) reads in that currency, the held one aside
	const held = $derived(holding?.security.currency ?? '');
	const rate = $derived(holding?.security.tradingCurrency ? tradingRate(holding.price) : undefined);
	const cur = $derived(rate !== undefined ? (holding?.security.tradingCurrency ?? held) : held);
	const traded = $derived(rate !== undefined);
	/** An amount in the page's currency. */
	const shownMoney = (m: Money) => money(traded ? inTrading(m, rate as number, cur) : m);
	/** A unit price of the held currency in the page's currency. */
	const shownUnit = (v: string) => unit(traded ? String(Number(v) * (rate as number)) : v, cur);
	// the day's move in the trading currency (the held one would carry the exchange rate's move too)
	const tradingDay = $derived(
		traded && holding
			? tradingDayChange(holding.quantity, holding.price, holding.previousPrice, cur)
			: undefined
	);
	const series = $derived(traded ? tradingSeries(prices) : prices);
	const shown = $derived(today ? inRange(series, today, range) : []);
	const rangeReturn = $derived(periodReturn(shown));
	const avg = $derived(
		holding?.averageCost ? Number(holding.averageCost) * (traded ? (rate as number) : 1) : undefined
	);
	const sources = $derived(
		[...new Set(prices.map((p) => p.source))].sort().map((s) => t(`holding.source.${s}` as Key))
	);
	const portfolioHref = resolve('/(app)/more/portfolio');
	const costKnown = $derived(!!holding && !holding.costUnknown);
</script>

<svelte:head>
	<title>{pageTitle(holding ? holding.security.symbol : t('holding.title'))}</title>
</svelte:head>

<p class="mb-2 text-sm">
	<a class="text-muted-foreground hover:underline" href={portfolioHref}>
		← {t('portfolio.title')}
	</a>
</p>
<FormError message={error} />
{#if !households.loaded || (!holding && !error)}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{:else if holding}
	<h1 class="text-3xl font-semibold tracking-tight">
		{holding.security.symbol}
		<span class="text-xl font-normal text-muted-foreground">{holding.security.name}</span>
	</h1>
	<p class="mt-1 mb-6 flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
		<Badge variant="secondary">{t(`holding.kind.${holding.security.kind}` as Key)}</Badge>
		<span>{cur}</span>
		{#if traded}<span>· {t('holding.heldIn', { currency: held })}</span>{/if}
		{#if holding.security.isin}<span>ISIN {holding.security.isin}</span>{/if}
		{#if holding.accountId && holding.accounts[0]}
			<span>· {holding.accounts[0].accountName}</span>
			<a
				class="underline"
				href={resolve('/(app)/holdings/[securityId]', { securityId: holding.security.id })}
			>
				{t('holding.allAccounts')}
			</a>
		{/if}
	</p>

	<div
		class="grid grid-cols-[minmax(0,1fr)] items-start gap-6 xl:grid-cols-2 xl:[&>:first-child]:col-span-full xl:[&>:last-child]:col-span-full"
	>
		<Card.Root class="gap-4 rounded-2xl border-none p-5 shadow-sm">
			<dl class="grid grid-cols-2 gap-4 text-sm sm:grid-cols-4">
				<div>
					<dt class="text-muted-foreground">{t('holding.lastPrice')}</dt>
					<dd class="text-xl font-semibold tabular-nums">
						{holding.price
							? unit(
									holding.price.tradingPrice && traded
										? holding.price.tradingPrice
										: holding.price.price,
									cur
								)
							: '–'}
					</dd>
					{#if traded && holding.price}
						<dd class="text-xs text-muted-foreground tabular-nums">
							{unit(holding.price.price, held)}
						</dd>
					{/if}
					{#if holding.price}
						<dd class="text-xs text-muted-foreground">
							{t('holding.priceOn', {
								date: day(holding.price.date),
								source: t(`holding.source.${holding.price.source}` as Key)
							})}
						</dd>
					{/if}
				</div>
				<div>
					<dt class="text-muted-foreground">{t('holding.dayChange')}</dt>
					{#if tradingDay}
						<dd class="text-xl tabular-nums {tone(tradingDay.change)}">
							{money(tradingDay.change)}
						</dd>
						<dd class="text-xs tabular-nums {ratioTone(tradingDay.ratio)}">
							{percent(tradingDay.ratio)}
						</dd>
					{:else if holding.dayChange && holding.dayChangeRatio}
						<dd class="text-xl tabular-nums {tone(holding.dayChange)}">
							{shownMoney(holding.dayChange)}
						</dd>
						<dd class="text-xs tabular-nums {ratioTone(holding.dayChangeRatio)}">
							{percent(Number(holding.dayChangeRatio))}
						</dd>
					{:else}
						<dd class="text-xl">–</dd>
					{/if}
				</div>
				<div>
					<dt class="text-muted-foreground">{t('invest.col.quantity')}</dt>
					<dd class="text-xl tabular-nums">{localeDecimal(holding.quantity, decimal)}</dd>
				</div>
				<div>
					<dt class="text-muted-foreground">{t('holding.weight')}</dt>
					<dd class="text-xl tabular-nums">
						{holding.weight ? formatRatio(holding.weight) : '–'}
					</dd>
					<dd class="text-xs text-muted-foreground">
						{holding.accountId ? t('holding.weight.account') : t('holding.weight.portfolio')}
					</dd>
				</div>
				<div>
					<dt class="text-muted-foreground">{t('holding.averageCost')}</dt>
					<dd class="text-xl tabular-nums">
						{holding.averageCost ? shownUnit(holding.averageCost) : '–'}
					</dd>
					{#if traded && holding.averageCost}
						<dd class="text-xs text-muted-foreground tabular-nums">
							{unit(holding.averageCost, held)}
						</dd>
					{/if}
				</div>
				<div>
					<dt class="text-muted-foreground">{t('invest.col.cost')}</dt>
					<dd class="text-xl tabular-nums">
						{costKnown ? shownMoney(holding.costBasis) : t('invest.costUnknown')}
					</dd>
					{#if traded && costKnown}
						<dd class="text-xs text-muted-foreground tabular-nums">{money(holding.costBasis)}</dd>
					{/if}
				</div>
				<div>
					<dt class="text-muted-foreground">{t('invest.col.value')}</dt>
					<dd class="text-xl font-semibold tabular-nums">
						{holding.value ? shownMoney(holding.value) : '–'}
					</dd>
					{#if traded && holding.value}
						<dd class="text-xs text-muted-foreground tabular-nums">{money(holding.value)}</dd>
					{:else if holding.referenceValue && holding.referenceValue.currency !== holding.security.currency}
						<dd class="text-xs text-muted-foreground tabular-nums">
							≈ {money(holding.referenceValue)}
						</dd>
					{/if}
				</div>
				<div>
					<dt class="text-muted-foreground">{t('invest.col.gain')}</dt>
					<dd class="text-xl tabular-nums {tone(holding.gain)}">
						{holding.gain ? shownMoney(holding.gain) : '–'}
					</dd>
					{#if traded && holding.gain}
						<dd class="text-xs text-muted-foreground tabular-nums">{money(holding.gain)}</dd>
					{/if}
					{#if holding.simpleReturn}
						<dd
							class="text-xs tabular-nums {isNegative(holding.simpleReturn)
								? 'text-destructive'
								: ''}"
						>
							{formatRatio(holding.simpleReturn)}
						</dd>
					{/if}
				</div>
			</dl>
			{#if holding.incomplete}
				<p class="text-sm text-muted-foreground">{t('invest.incomplete.hint')}</p>
			{/if}
			<p class="text-xs text-muted-foreground">{t('invest.simpleReturn')}</p>
		</Card.Root>

		<section class="space-y-2">
			<h2 class="px-1 text-lg font-semibold">{t('holding.history')}</h2>
			<Card.Root class="gap-3 rounded-2xl border-none p-5 shadow-sm">
				<div class="flex flex-wrap items-center gap-2">
					<div class="flex flex-wrap gap-1" role="group" aria-label={t('holding.range')}>
						{#each RANGES as key (key)}
							<Button
								size="sm"
								variant={range === key ? 'default' : 'outline'}
								aria-pressed={range === key}
								onclick={() => (range = key)}
							>
								{t(`holding.range.${key}` as Key)}
							</Button>
						{/each}
					</div>
					{#if rangeReturn !== null}
						<p class="ml-auto text-sm">
							<span class="text-muted-foreground">{t('holding.periodReturn')}</span>
							<span class="font-medium tabular-nums {ratioTone(rangeReturn)}">
								{percent(rangeReturn)}
							</span>
						</p>
					{/if}
				</div>
				{#if backfilling}
					<p class="text-sm text-muted-foreground" aria-live="polite">
						{t('holding.history.loading')}
					</p>
				{/if}
				{#if shown.length >= 2}
					<PriceChart points={shown} currency={cur} averageCost={avg} />
				{:else if !backfilling}
					<p class="text-sm text-muted-foreground">
						{holding.priceProvider ? t('holding.history.few') : t('holding.history.off')}
					</p>
				{/if}
				{#if backfillNote}
					<p class="text-sm text-destructive">{backfillNote}</p>
				{/if}
				{#if sources.length > 0}
					<p class="text-xs text-muted-foreground">
						{t('holding.history.sources', { sources: sources.join(', ') })}
						{#if holding?.security.priceSymbol}
							{t('holding.history.symbol', { symbol: holding.security.priceSymbol })}
						{/if}
					</p>
				{/if}
			</Card.Root>
		</section>

		<section class="space-y-2">
			<h2 class="px-1 text-lg font-semibold">{t('holding.accounts')}</h2>
			<Card.Root class="rounded-2xl border-none p-5 shadow-sm">
				<div class="overflow-x-auto">
					<table class="w-full text-sm sm:min-w-[32rem]">
						<thead>
							<tr class="text-left text-muted-foreground">
								<th class="py-2 pr-3 font-medium">{t('holding.account')}</th>
								<th class="py-2 pr-3 text-right font-medium">{t('invest.col.quantity')}</th>
								<th class="py-2 pr-3 text-right font-medium">{t('invest.col.value')}</th>
								<th class="py-2 pr-3 text-right font-medium">{t('invest.col.gain')}</th>
								<th class="py-2 text-right font-medium">{t('holding.weight')}</th>
							</tr>
						</thead>
						<tbody>
							{#each holding.accounts as a (a.accountId)}
								<tr class="border-t">
									<td class="py-2 pr-3">
										<a
											class="hover:underline"
											href={resolve('/(app)/accounts/[accountId]', { accountId: a.accountId })}
										>
											{a.accountName}
										</a>
										{#if a.positionsSource === 'connector'}
											<Badge variant="secondary" class="ml-1">{t('invest.source.connector')}</Badge>
										{/if}
									</td>
									<td class="py-2 pr-3 text-right tabular-nums">
										{localeDecimal(a.position.quantity, decimal)}
									</td>
									<td class="py-2 pr-3 text-right tabular-nums">
										{a.position.value ? money(a.position.value) : '–'}
									</td>
									<td class="py-2 pr-3 text-right tabular-nums {tone(a.position.gain)}">
										{a.position.gain ? money(a.position.gain) : '–'}
									</td>
									<td class="py-2 text-right tabular-nums">
										{a.position.weight ? formatRatio(a.position.weight) : '–'}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</Card.Root>
		</section>

		<section class="space-y-2">
			<h2 class="px-1 text-lg font-semibold">{t('invest.operations')}</h2>
			<Card.Root class="rounded-2xl border-none p-5 shadow-sm">
				{#if holding.operations.length === 0}
					<p class="text-sm text-muted-foreground">{t('holding.noOperations')}</p>
				{:else}
					<div class="overflow-x-auto">
						<table class="w-full text-sm sm:min-w-[32rem]">
							<thead>
								<tr class="text-left text-muted-foreground">
									<th class="py-2 pr-3 font-medium">{t('invest.col.date')}</th>
									<th class="py-2 pr-3 font-medium">{t('invest.col.kind')}</th>
									<th class="py-2 pr-3 text-right font-medium">{t('invest.col.quantity')}</th>
									<th class="py-2 pr-3 text-right font-medium">{t('holding.unitPrice')}</th>
									<th class="py-2 text-right font-medium">{t('invest.col.amount')}</th>
								</tr>
							</thead>
							<tbody>
								{#each [...holding.operations].reverse() as op (op.id)}
									<tr class="border-t tabular-nums">
										<td class="py-2 pr-3">{day(op.date)}</td>
										<td class="py-2 pr-3">{t(`invest.op.kind.${op.kind}` as Key)}</td>
										<td class="py-2 pr-3 text-right">
											{op.quantity ? localeDecimal(op.quantity, decimal) : '–'}
										</td>
										<td class="py-2 pr-3 text-right">
											{op.price ? unit(op.price, holding.security.currency) : '–'}
										</td>
										<td class="py-2 text-right">{money(op.amount)}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
				{#if holding.accounts.some((a) => a.positionsSource === 'connector')}
					<p class="mt-2 text-xs text-muted-foreground">{t('holding.snapshotNote')}</p>
				{/if}
			</Card.Root>
		</section>
	</div>
{/if}
