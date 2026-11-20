<script lang="ts">
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { decimalSeparator } from '#lib/i18n/format.js';
	import { formatRatio, isNegative, localeDecimal } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type Valuation = components['schemas']['Valuation'];

	/** The Positions of one Account, with its totals in the valuation's currency. */
	let { valuation }: { valuation: Valuation } = $props();

	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	const tone = (m: Money | undefined) =>
		m && minorOf(m) < 0n ? 'text-destructive' : 'text-emerald-600 dark:text-emerald-400';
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
				<th class="py-2 pr-3 text-right font-medium">{t('invest.col.value')}</th>
				<th class="py-2 pr-3 text-right font-medium">{t('invest.col.gain')}</th>
				<th class="hidden py-2 text-right font-medium sm:table-cell">{t('invest.col.return')}</th>
			</tr>
		</thead>
		<tbody>
			{#each valuation.positions as p (p.security.id)}
				<tr class="border-t align-top">
					<td class="py-2 pr-3">
						<span class="font-medium">{p.security.symbol}</span>
						<span class="block text-xs text-muted-foreground">{p.security.name}</span>
						<span class="block text-xs text-muted-foreground tabular-nums sm:hidden">
							{localeDecimal(p.quantity, decimalSeparator())} · {money(p.costBasis)}
						</span>
					</td>
					<td class="hidden py-2 pr-3 text-right tabular-nums sm:table-cell">
						{localeDecimal(p.quantity, decimalSeparator())}
					</td>
					<td class="hidden py-2 pr-3 text-right tabular-nums sm:table-cell">
						{money(p.costBasis)}
					</td>
					{#if p.value && p.gain}
						<td class="py-2 pr-3 text-right tabular-nums">{money(p.value)}</td>
						<td class="py-2 pr-3 text-right tabular-nums {tone(p.gain)}">{money(p.gain)}</td>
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
{#if valuation.incomplete > 0}
	<p class="mt-2 text-sm text-muted-foreground">
		{t('invest.incomplete.count', { count: valuation.incomplete })}
	</p>
{/if}
