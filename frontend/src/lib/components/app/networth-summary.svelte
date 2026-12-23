<script lang="ts">
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import type { components } from '#lib/api/schema.js';

	type NetWorth = components['schemas']['NetWorth'];

	/** The Net worth figure and its three parts. */
	let { netWorth }: { netWorth: NetWorth } = $props();

	const PARTS = [
		{ key: 'assets', hue: 'teal' },
		{ key: 'investments', hue: 'violet' },
		{ key: 'liabilities', hue: 'red' }
	] as const;
	const money = (m: NetWorth['total']) => formatMoney(minorOf(m), m.currency);
</script>

<div class="flex flex-wrap items-center gap-x-8 gap-y-3">
	<p class="text-3xl font-bold tracking-tight tabular-nums">{money(netWorth.total)}</p>
	<dl class="grid min-w-64 flex-1 grid-cols-[repeat(auto-fit,minmax(6.5rem,1fr))] gap-3 text-sm">
		{#each PARTS as p (p.key)}
			<div>
				<dt class="flex items-center gap-1.5 text-muted-foreground">
					<span
						class="size-2.5 rounded-full"
						style:background-color="var(--hue-{p.hue}-solid)"
						aria-hidden="true"
					></span>
					{t(`networth.${p.key}`)}
				</dt>
				<dd class="font-semibold tabular-nums">{money(netWorth[p.key])}</dd>
			</div>
		{/each}
	</dl>
</div>
{#if netWorth.incompleteAccountIds.length > 0}
	<p class="text-sm text-muted-foreground">
		{t('networth.incomplete', { count: netWorth.incompleteAccountIds.length })}
	</p>
{/if}
