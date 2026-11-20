<script lang="ts">
	import { formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf } from '#lib/ledger/money.js';
	import type { components } from '#lib/api/schema.js';

	type NetWorth = components['schemas']['NetWorth'];

	/** The Net worth figure and its three parts. */
	let { netWorth }: { netWorth: NetWorth } = $props();

	const money = (m: NetWorth['total']) => formatMoney(minorOf(m), m.currency);
</script>

<p class="text-3xl font-semibold tracking-tight tabular-nums">{money(netWorth.total)}</p>
<dl class="grid grid-cols-3 gap-3 text-sm">
	<div>
		<dt class="text-muted-foreground">{t('networth.assets')}</dt>
		<dd class="tabular-nums">{money(netWorth.assets)}</dd>
	</div>
	<div>
		<dt class="text-muted-foreground">{t('networth.investments')}</dt>
		<dd class="tabular-nums">{money(netWorth.investments)}</dd>
	</div>
	<div>
		<dt class="text-muted-foreground">{t('networth.liabilities')}</dt>
		<dd class="tabular-nums">{money(netWorth.liabilities)}</dd>
	</div>
</dl>
{#if netWorth.incompleteAccountIds.length > 0}
	<p class="text-sm text-muted-foreground">
		{t('networth.incomplete', { count: netWorth.incompleteAccountIds.length })}
	</p>
{/if}
