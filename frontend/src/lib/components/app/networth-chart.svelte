<script lang="ts">
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { minorDigits, minorOf } from '#lib/ledger/money.js';
	import { linePath, nearestIndex, niceTicks, scaleY, tickFormat } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type NetWorth = components['schemas']['NetWorth'];

	/** A line of the Net worth over time (oldest first), with a value axis, dates, a tooltip and the figures as a table. */
	let { points }: { points: NetWorth[] } = $props();

	let width = $state(0);
	let hover = $state<number | null>(null);
	const height = 240;
	const margin = { top: 12, right: 12, bottom: 24, left: 64 };

	const values = $derived(points.map((p) => minorOf(p.total)));
	const currency = $derived(points[0]?.currency ?? '');
	const digits = $derived(minorDigits(currency) ?? 2);
	const ticks = $derived(niceTicks(...range(values), 4, 10 ** digits));
	const fmt = $derived(
		tickFormat(ticks.length > 1 ? ticks[1] - ticks[0] : 1, ticks[ticks.length - 1] ?? 0, digits)
	);
	const lo = $derived(ticks[0] ?? 0);
	const hi = $derived(ticks[ticks.length - 1] ?? 0);
	const plotW = $derived(Math.max(0, width - margin.left - margin.right));
	const plotH = height - margin.top - margin.bottom;
	const xs = $derived(
		points.map(
			(_, i) => margin.left + (points.length === 1 ? plotW / 2 : (i / (points.length - 1)) * plotW)
		)
	);
	const ys = $derived(values.map((v) => scaleY(Number(v), lo, hi, plotH, margin.top)));
	const coords = $derived(width > 0 ? xs.map((x, i) => ({ x, y: ys[i] })) : []);
	const money = (minor: bigint) => formatMoney(minor, currency);
	const day = (d: string) => formatDate(`${d}T00:00:00`);
	const shortDay = (d: string) => formatDate(`${d}T00:00:00`, { day: 'numeric', month: 'short' });
	const compact = (minor: number) =>
		new Intl.NumberFormat(i18n.tag, {
			style: 'currency',
			currency,
			notation: fmt.compact ? 'compact' : 'standard',
			minimumFractionDigits: fmt.compact ? 0 : fmt.fraction,
			maximumFractionDigits: fmt.fraction
		}).format(minor / 10 ** digits);
	// first, middle and last date, anchored so that none overflows the plot
	const xLabels = $derived(
		points.length < 2
			? [{ i: 0, anchor: 'middle' }]
			: [
					{ i: 0, anchor: 'start' },
					...(points.length > 4
						? [{ i: Math.floor((points.length - 1) / 2), anchor: 'middle' }]
						: []),
					{ i: points.length - 1, anchor: 'end' }
				]
	);

	function range(v: bigint[]): [number, number] {
		const n = v.map(Number);
		return [Math.min(...n), Math.max(...n)];
	}

	function track(e: PointerEvent) {
		const rect = (e.currentTarget as SVGElement).getBoundingClientRect();
		const i = nearestIndex(xs, e.clientX - rect.left);
		hover = i < 0 ? null : i;
	}

	const tip = $derived.by(() => {
		if (hover === null || !points[hover]) return null;
		const text = money(values[hover]);
		const label = day(points[hover].date);
		const w = Math.max(text.length * 7.5, label.length * 6.5) + 20;
		const x = Math.min(Math.max(xs[hover] - w / 2, margin.left), width - margin.right - w);
		const y = ys[hover] > 70 ? ys[hover] - 56 : ys[hover] + 12;
		return { x, y, w, text, label };
	});
</script>

<div class="w-full" bind:clientWidth={width}>
	{#if coords.length > 0}
		<svg
			viewBox={`0 0 ${width} ${height}`}
			{width}
			{height}
			role="img"
			aria-label={t('networth.chart')}
			class="block h-auto max-w-full touch-pan-y text-primary select-none"
			onpointermove={track}
			onpointerdown={track}
			onpointerleave={() => (hover = null)}
		>
			{#each ticks as tick (tick)}
				{@const y = scaleY(tick, lo, hi, plotH, margin.top)}
				<line
					x1={margin.left}
					x2={width - margin.right}
					y1={y}
					y2={y}
					class="stroke-border"
					stroke-width="1"
				/>
				<text
					x={margin.left - 8}
					{y}
					dy="0.32em"
					text-anchor="end"
					class="fill-muted-foreground text-[11px] tabular-nums"
					aria-hidden="true"
				>
					{compact(tick)}
				</text>
			{/each}
			<path
				d={linePath(coords)}
				fill="none"
				stroke="currentColor"
				stroke-width="2"
				stroke-linejoin="round"
			/>
			{#if coords.length <= 40}
				{#each coords as c, i (i)}
					<circle cx={c.x} cy={c.y} r="2.5" fill="currentColor" />
				{/each}
			{/if}
			{#each xLabels as l (l.i)}
				<text
					x={xs[l.i]}
					y={height - 6}
					text-anchor={l.anchor}
					class="fill-muted-foreground text-[11px]"
					aria-hidden="true"
				>
					{shortDay(points[l.i].date)}
				</text>
			{/each}
			{#if tip && hover !== null}
				<line
					x1={xs[hover]}
					x2={xs[hover]}
					y1={margin.top}
					y2={margin.top + plotH}
					class="stroke-muted-foreground"
					stroke-dasharray="3 3"
				/>
				<circle
					cx={xs[hover]}
					cy={ys[hover]}
					r="5"
					fill="currentColor"
					class="stroke-card"
					stroke-width="2"
				/>
				<g aria-hidden="true">
					<rect
						x={tip.x}
						y={tip.y}
						width={tip.w}
						height="44"
						rx="8"
						class="fill-popover stroke-border"
					/>
					<text x={tip.x + 10} y={tip.y + 17} class="fill-muted-foreground text-[11px]">
						{tip.label}
					</text>
					<text
						x={tip.x + 10}
						y={tip.y + 35}
						class="fill-foreground text-[13px] font-semibold tabular-nums"
					>
						{tip.text}
					</text>
				</g>
			{/if}
		</svg>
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
