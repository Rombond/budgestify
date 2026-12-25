<script lang="ts">
	import { formatList, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { components } from '#lib/api/schema.js';
	import type { ForecastTotals } from '#lib/budget/scenario.js';
	import { minorOf } from '#lib/ledger/money.js';

	/** What the Left to live holds from other currencies, and what it leaves out for want of an exchange rate. */
	let { data, class: className }: { data: components['schemas']['LeftToLive']; class?: string } =
		$props();

	const amounts = (list: ForecastTotals[]) =>
		formatList(list.map((x) => formatMoney(minorOf(x.leftToLive), x.currency)));
</script>

{#if data.converted?.length}
	<p class={className}>{t('home.ltl.converted', { amounts: amounts(data.converted) })}</p>
{/if}
{#if data.unconverted?.length}
	<p class={className}>{t('home.ltl.unconverted', { amounts: amounts(data.unconverted) })}</p>
{/if}
