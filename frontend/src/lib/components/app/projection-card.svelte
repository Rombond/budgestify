<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import type { operations } from '#lib/api/schema.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	type Projection =
		operations['getAccountProjection']['responses']['200']['content']['application/json'];

	/** The expected balance of an Account: what is planned on it, its lowest point, and when. */
	let { accountId }: { accountId: string } = $props();

	let projection = $state<Projection | null>(null);
	let width = $state(0);

	// silent when it fails: the Account's page is complete without it
	$effect(() => {
		const id = accountId;
		let stale = false;
		projection = null;
		void request(
			api.GET('/accounts/{accountId}/projection', { params: { path: { accountId: id } } })
		).then((res) => {
			if (!stale && res.ok) projection = res.data;
		});
		return () => {
			stale = true;
		};
	});

	const HEIGHT = 120;
	const PAD = 8;
	const day = (d: string) => Date.parse(`${d}T00:00:00Z`) / 86_400_000;
	const date = (d: string) => formatDate(`${d}T00:00:00`);
	const money = (m: Money) => formatMoney(minorOf(m), m.currency);

	// geometry only: amounts become pixels, never sums
	const chart = $derived.by(() => {
		if (!projection || projection.points.length < 2 || width === 0) return null;
		const ps = projection.points.map((p) => ({ x: day(p.date), y: Number(minorOf(p.balance)) }));
		const [x0, x1] = [ps[0].x, ps[ps.length - 1].x];
		const top = Math.max(0, ...ps.map((p) => p.y));
		const bottom = Math.min(0, ...ps.map((p) => p.y));
		const x = (v: number) => PAD + ((v - x0) / (x1 - x0)) * (width - 2 * PAD);
		const y = (v: number) => PAD + ((top - v) / (top - bottom || 1)) * (HEIGHT - 2 * PAD);
		const line = ps
			.map((p, i) => (i === 0 ? `M${x(p.x)},${y(p.y)}` : `H${x(p.x)}V${y(p.y)}`))
			.join('');
		const low = projection.lowest;
		return { line, zero: y(0), low: { x: x(day(low.date)), y: y(Number(minorOf(low.balance))) } };
	});
	const negative = $derived(Boolean(projection && minorOf(projection.lowest.balance) < 0n));
</script>

{#if projection && (projection.items.length > 0 || projection.points.length > 1 || projection.overdue > 0)}
	<Card.Root class="mb-6 rounded-2xl border-none shadow-sm">
		<Card.Header>
			<Card.Title>{t('projection.title')}</Card.Title>
			<Card.Description>{t('projection.hint')}</Card.Description>
		</Card.Header>
		<Card.Content class="flex flex-col gap-3">
			<p class={['font-medium', negative && 'text-destructive']}>
				{t('projection.lowest', {
					amount: money(projection.lowest.balance),
					date: date(projection.lowest.date)
				})}
			</p>
			<div bind:clientWidth={width}>
				{#if chart}
					<svg {width} height={HEIGHT} aria-hidden="true" class="block">
						<line
							x1={PAD}
							x2={width - PAD}
							y1={chart.zero}
							y2={chart.zero}
							class="stroke-border"
							stroke-dasharray="4 4"
						/>
						<path d={chart.line} fill="none" stroke-width="2" class="stroke-primary" />
						<circle
							cx={chart.low.x}
							cy={chart.low.y}
							r="4"
							class={negative ? 'fill-destructive' : 'fill-primary'}
						/>
					</svg>
				{/if}
			</div>
			<ul class="divide-y text-sm">
				{#each projection.items as it (`${it.chargeId}|${it.date}`)}
					<li class="flex items-center gap-3 py-1.5">
						<span class="w-24 shrink-0 text-muted-foreground">{date(it.date)}</span>
						<a
							class="min-w-0 flex-1 truncate underline-offset-4 hover:underline"
							href={resolve('/(app)/recurring/[chargeId]', { chargeId: it.chargeId })}
						>
							{it.chargeName}
						</a>
						<span class="tabular-nums">{money(it.amount)}</span>
					</li>
				{/each}
			</ul>
			{#if projection.notIncluded > 0}
				<p class="text-xs text-muted-foreground">
					{t('projection.notIncluded', { count: projection.notIncluded })}
				</p>
			{/if}
			{#if projection.overdue > 0}
				<p class="text-xs text-muted-foreground">
					{t('projection.overdue', { count: projection.overdue })}
				</p>
			{/if}
		</Card.Content>
	</Card.Root>
{/if}
