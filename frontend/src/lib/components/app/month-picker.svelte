<script lang="ts">
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { shiftMonth, validMonth } from '#lib/budget/month.js';
	import ChevronLeftIcon from '@lucide/svelte/icons/chevron-left';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	/** month: YYYY-MM; onchange gets the newly picked month. */
	let { month, onchange }: { month: string; onchange: (month: string) => void } = $props();

	const label = $derived(formatDate(`${month}-01T00:00:00`, { month: 'long', year: 'numeric' }));
</script>

<div class="flex items-center gap-1">
	<Button
		variant="ghost"
		size="icon"
		aria-label={t('budget.month.previous')}
		disabled={!validMonth(shiftMonth(month, -1))}
		onclick={() => onchange(shiftMonth(month, -1))}
	>
		<ChevronLeftIcon />
	</Button>
	<label class="relative">
		<span class="sr-only">{t('budget.month.label')}</span>
		<input
			type="month"
			class="h-9 rounded-md border border-input bg-transparent px-2.5 text-sm font-medium capitalize shadow-xs dark:bg-input/30"
			value={month}
			min="1900-01"
			max="2200-12"
			title={label}
			onchange={(e) => {
				const v = e.currentTarget.value;
				if (validMonth(v)) onchange(v);
			}}
		/>
	</label>
	<Button
		variant="ghost"
		size="icon"
		aria-label={t('budget.month.next')}
		disabled={!validMonth(shiftMonth(month, 1))}
		onclick={() => onchange(shiftMonth(month, 1))}
	>
		<ChevronRightIcon />
	</Button>
</div>
