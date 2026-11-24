<script lang="ts">
	import { formatDate } from '#lib/i18n/format.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { minorDigits } from '#lib/ledger/money.js';
	import { linePath, nearestIndex, niceTicks, scaleY, tickFormat } from '#lib/portfolio/format.js';
	import type { PricePoint } from '#lib/portfolio/range.js';

	/**
	 * A Security's Price over time (oldest first) with the average cost as a dashed horizontal line. Prices are
	 * decimals in the Security's currency; the chart only draws them, so a float scale is fine here.
	 */
	let {
		points,
		currency,
		averageCost
	}: { points: PricePoint[]; currency: string; averageCost?: number } = $props();

	let width = $state(0);
	let hover = $state<number | null>(null);
	const height = 260;
	const margin = { top: 12, right: 12, bottom: 24, left: 64 };

	const values = $derived(points.map((p) => Number(p.price)));
	const digits = $derived(minorDigits(currency) ?? 2);
	// a sub-unit price needs finer axis steps
	const axisDigits = $derived(Math.min(...values, averageCost ?? Infinity) < 1 ? 4 : digits);
	const scale = $derived(10 ** axisDigits);
	const lows = $derived(
		values.length > 0 ? [Math.min(...values), ...(averageCost ? [averageCost] : [])] : [0]
	);
	const highs = $derived(
		values.length > 0 ? [Math.max(...values), ...(averageCost ? [averageCost] : [])] : [0]
	);
	const ticks = $derived(
		values.length > 0
			? niceTicks(Math.min(...lows) * scale, Math.max(...highs) * scale, 4, scale)
			: []
	);
	const fmt = $derived(
		tickFormat(ticks.length > 1 ? ticks[1] - ticks[0] : 1, ticks[ticks.length - 1] ?? 0, axisDigits)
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
	const ys = $derived(values.map((v) => scaleY(v * scale, lo, hi, plotH, margin.top)));
	const coords = $derived(width > 0 ? xs.map((x, i) => ({ x, y: ys[i] })) : []);
	const costY = $derived(
		averageCost ? scaleY(averageCost * scale, lo, hi, plotH, margin.top) : null
	);
	const price = (v: number) =>
		new Intl.NumberFormat(i18n.tag, {
			style: 'currency',
			currency,
			minimumFractionDigits: digits,
			maximumFractionDigits: Math.max(digits, axisDigits)
		}).format(v);
	const compact = (v: number) =>
		new Intl.NumberFormat(i18n.tag, {
			style: 'currency',
			currency,
			notation: fmt.compact ? 'compact' : 'standard',
			minimumFractionDigits: fmt.compact ? 0 : fmt.fraction,
			maximumFractionDigits: fmt.fraction
		}).format(v / scale);
	const day = (d: string) => formatDate(`${d}T00:00:00`);
	const shortDay = (d: string) =>
		formatDate(`${d}T00:00:00`, { day: 'numeric', month: 'short', year: '2-digit' });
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

	function track(e: PointerEvent) {
		const rect = (e.currentTarget as SVGElement).getBoundingClientRect();
		const i = nearestIndex(xs, e.clientX - rect.left);
		hover = i < 0 ? null : i;
	}

	const tip = $derived.by(() => {
		if (hover === null || !points[hover]) return null;
		const text = price(values[hover]);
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
			aria-label={t('holding.chart')}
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
			{#if costY !== null}
				<line
					x1={margin.left}
					x2={width - margin.right}
					y1={costY}
					y2={costY}
					class="stroke-amber-500"
					stroke-width="1.5"
					stroke-dasharray="6 4"
				/>
				<text
					x={width - margin.right}
					y={costY - 4}
					text-anchor="end"
					class="fill-amber-600 text-[11px] dark:fill-amber-400"
					aria-hidden="true"
				>
					{t('holding.averageCost')}
				</text>
			{/if}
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
