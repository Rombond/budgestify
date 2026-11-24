<script lang="ts">
	import { resolve } from '$app/paths';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { formatRatio, isNegative, localeDecimal } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type Valuation = components['schemas']['Valuation'];

	/** The Positions of one Account, with its totals in the valuation's currency. */
	let { valuation }: { valuation: Valuation } = $props();

	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	const tone = (m: Money | undefined) =>
		!m ? '' : minorOf(m) < 0n ? 'text-destructive' : 'text-emerald-600 dark:text-emerald-400';
	/** A Connector's snapshot older than a week is flagged: its values may be out of date. */
	const STALE_MS = 7 * 24 * 3600 * 1000;
	const stale = $derived(
		valuation.positionsSource === 'connector' &&
			!!valuation.positionsSyncedAt &&
			Date.now() - new Date(valuation.positionsSyncedAt).getTime() > STALE_MS
	);
	/** A Connector's cash counts in the value only (it costs what it is worth). */
	const fedCash = (p: Valuation['positions'][number]) =>
		valuation.positionsSource === 'connector' && p.security.kind === 'cash';
	const holdingPath = (securityId: string) =>
		resolve('/(app)/holdings/[securityId]', { securityId });
	/** A Price moves the day change; positions without two provider or Connector Prices show a dash. */
	const unit = (price: string, currency: string) =>
		new Intl.NumberFormat(i18n.tag, {
			style: 'currency',
			currency,
			maximumFractionDigits: 4
		}).format(Number(price));
	const dayRatio = (r: string | undefined) =>
		r === undefined
			? ''
			: new Intl.NumberFormat(i18n.tag, {
					style: 'percent',
					minimumFractionDigits: 2,
					maximumFractionDigits: 2,
					signDisplay: 'exceptZero'
				}).format(Number(r));
	const partialCost = $derived(valuation.positions.some((p) => p.costUnknown || fedCash(p)));
</script>

<div class="overflow-x-auto">
	<table class="w-full text-sm sm:min-w-[40rem]">
		<thead>
			<tr class="text-left text-muted-foreground">
				<th class="py-2 pr-3 font-medium">{t('invest.col.security')}</th>
				<th class="hidden py-2 pr-3 text-right font-medium sm:table-cell">
					{t('invest.col.quantity')}
				</th>
				<th class="hidden py-2 pr-3 text-right font-medium sm:table-cell">
					{t('invest.col.cost')}
				</th>
				<th class="hidden py-2 pr-3 text-right font-medium md:table-cell">
					{t('invest.col.price')}
				</th>
				<th class="hidden py-2 pr-3 text-right font-medium md:table-cell">
					{t('invest.col.dayChange')}
				</th>
				<th class="py-2 pr-3 text-right font-medium">{t('invest.col.value')}</th>
				<th class="py-2 pr-3 text-right font-medium">{t('invest.col.gain')}</th>
				<th class="hidden py-2 text-right font-medium sm:table-cell">{t('invest.col.return')}</th>
			</tr>
		</thead>
		<tbody>
			{#each valuation.positions as p (p.security.id)}
				<tr class="border-t align-top">
					<td class="py-2 pr-3">
						<!-- eslint-disable svelte/no-navigation-without-resolve -- resolved route plus a query -->
						<a
							class="font-medium hover:underline"
							href={`${holdingPath(p.security.id)}?account=${encodeURIComponent(valuation.accountId)}`}
						>
							{p.security.symbol}
						</a>
						<!-- eslint-enable svelte/no-navigation-without-resolve -->
						<span class="block text-xs text-muted-foreground">{p.security.name}</span>
						<span class="block text-xs text-muted-foreground tabular-nums sm:hidden">
							{localeDecimal(p.quantity, decimalSeparator())} · {p.costUnknown
								? t('invest.costUnknown')
								: money(p.costBasis)}
						</span>
					</td>
					<td class="hidden py-2 pr-3 text-right tabular-nums sm:table-cell">
						{localeDecimal(p.quantity, decimalSeparator())}
					</td>
					<td class="hidden py-2 pr-3 text-right tabular-nums sm:table-cell">
						{p.costUnknown ? t('invest.costUnknown') : fedCash(p) ? '–' : money(p.costBasis)}
					</td>
					<td class="hidden py-2 pr-3 text-right tabular-nums md:table-cell">
						{p.price && p.security.kind !== 'cash'
							? p.security.tradingCurrency && p.price.tradingPrice
								? unit(p.price.tradingPrice, p.security.tradingCurrency)
								: unit(p.price.price, p.security.currency)
							: '–'}
					</td>
					<td
						class="hidden py-2 pr-3 text-right tabular-nums md:table-cell {p.dayChange
							? tone(p.dayChange)
							: ''}"
					>
						{#if p.dayChange}
							{money(p.dayChange)}
							<span class="block text-xs">{dayRatio(p.dayChangeRatio)}</span>
						{:else}
							–
						{/if}
					</td>
					{#if p.value && (p.gain || p.costUnknown || fedCash(p))}
						<td class="py-2 pr-3 text-right tabular-nums">{money(p.value)}</td>
						<td class="py-2 pr-3 text-right tabular-nums {tone(p.gain)}">
							{p.gain ? money(p.gain) : '–'}
						</td>
						<td
							class="hidden py-2 text-right tabular-nums sm:table-cell {isNegative(p.simpleReturn)
								? 'text-destructive'
								: ''}"
						>
							{formatRatio(p.simpleReturn) || '–'}
						</td>
					{:else}
						<td class="py-2 text-right" colspan="3">
							<Badge variant="outline" title={t('invest.incomplete.hint')}>
								{t('invest.incomplete')}
							</Badge>
						</td>
					{/if}
				</tr>
			{/each}
		</tbody>
		<tfoot>
			<tr class="border-t font-medium">
				<td class="py-2 pr-3">{t('invest.totals')}</td>
				<td class="hidden sm:table-cell"></td>
				<td class="hidden py-2 pr-3 text-right tabular-nums sm:table-cell">
					{money(valuation.cost)}
				</td>
				<td class="hidden md:table-cell"></td>
				<td class="hidden md:table-cell"></td>
				<td class="py-2 pr-3 text-right tabular-nums">{money(valuation.value)}</td>
				<td class="py-2 pr-3 text-right tabular-nums {tone(valuation.gain)}">
					{money(valuation.gain)}
				</td>
				<td
					class="hidden py-2 text-right tabular-nums sm:table-cell {isNegative(
						valuation.simpleReturn
					)
						? 'text-destructive'
						: ''}"
				>
					{formatRatio(valuation.simpleReturn) || '–'}
				</td>
			</tr>
		</tfoot>
	</table>
</div>
{#if valuation.positionsSource === 'connector'}
	<p class="mt-2 flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
		<Badge variant="secondary">{t('invest.source.connector')}</Badge>
		{#if stale}
			<Badge variant="destructive">{t('invest.stale')}</Badge>
		{/if}
		{#if valuation.snapshotDate}
			<span>
				{t('invest.source.asOf', {
					date: formatDate(valuation.snapshotDate, { dateStyle: 'medium', timeZone: 'UTC' })
				})}
			</span>
		{/if}
	</p>
	{#if stale}
		<p class="mt-1 text-sm text-destructive">{t('invest.stale.note')}</p>
	{/if}
	<p class="mt-1 text-xs text-muted-foreground">{t('invest.source.note')}</p>
{/if}
{#if partialCost}
	<p class="mt-1 text-xs text-muted-foreground">{t('invest.costPartial.note')}</p>
{/if}
{#if valuation.incomplete > 0}
	<p class="mt-2 text-sm text-muted-foreground">
		{t('invest.incomplete.count', { count: valuation.incomplete })}
	</p>
{/if}
