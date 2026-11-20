<script lang="ts">
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { chartPoints, linePath } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type NetWorth = components['schemas']['NetWorth'];

	/** A line of the Net worth over time (oldest first), with the figures as a table. */
	let { points }: { points: NetWorth[] } = $props();

	let width = $state(0);
	const height = 200;
	const values = $derived(points.map((p) => minorOf(p.total)));
	const coords = $derived(width > 0 ? chartPoints(values, width, height) : []);
	const currency = $derived(points[0]?.currency ?? '');
	const money = (minor: bigint) => formatMoney(minor, currency);
	const day = (d: string) => formatDate(`${d}T00:00:00`);
</script>

<div class="w-full" bind:clientWidth={width}>
	{#if coords.length > 0}
		<svg
			viewBox={`0 0 ${width} ${height}`}
			{width}
			{height}
			role="img"
			aria-label={t('networth.chart')}
			class="block h-auto max-w-full text-primary"
		>
			<path
				d={linePath(coords)}
				fill="none"
				stroke="currentColor"
				stroke-width="2"
				stroke-linejoin="round"
			/>
			{#each coords as c, i (i)}
				<circle cx={c.x} cy={c.y} r={coords.length > 40 ? 0 : 3} fill="currentColor">
					<title>{day(points[i].date)}: {money(values[i])}</title>
				</circle>
			{/each}
		</svg>
		<div class="flex justify-between text-xs text-muted-foreground">
			<span>{day(points[0].date)}</span>
			<span>{day(points[points.length - 1].date)}</span>
		</div>
	{/if}
</div>
<details class="text-sm">
	<summary class="cursor-pointer text-muted-foreground">{t('networth.table')}</summary>
	<table class="mt-2 w-full">
		<thead>
			<tr class="text-left text-muted-foreground">
				<th class="py-1 pr-2 font-medium">{t('invest.col.date')}</th>
				<th class="py-1 pr-2 text-right font-medium">{t('networth.assets')}</th>
				<th class="py-1 pr-2 text-right font-medium">{t('networth.investments')}</th>
				<th class="py-1 pr-2 text-right font-medium">{t('networth.liabilities')}</th>
				<th class="py-1 text-right font-medium">{t('networth.total')}</th>
			</tr>
		</thead>
		<tbody>
			{#each [...points].reverse() as p (p.date)}
				<tr class="border-t tabular-nums">
					<td class="py-1 pr-2">{day(p.date)}</td>
					<td class="py-1 pr-2 text-right">{money(minorOf(p.assets))}</td>
					<td class="py-1 pr-2 text-right">{money(minorOf(p.investments))}</td>
					<td class="py-1 pr-2 text-right">{money(minorOf(p.liabilities))}</td>
					<td class="py-1 text-right font-medium">{money(minorOf(p.total))}</td>
				</tr>
			{/each}
		</tbody>
	</table>
</details>
