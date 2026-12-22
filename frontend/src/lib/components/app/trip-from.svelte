<script lang="ts">
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { loadSettlements } from '#lib/sharing/data.js';
	import { reopensSettled } from '#lib/sharing/settlements.js';

	/** The day someone new on a trip starts to share, and a warning when that re-divides settled expenses (#149). */
	let {
		id,
		householdId,
		value = $bindable()
	}: { id: string; householdId: string; value: string } = $props();

	let settlements = $state<{ status: string; date: string }[]>([]);
	$effect(() => {
		let stale = false;
		settlements = [];
		void loadSettlements(householdId).then((res) => {
			if (!stale && res.ok) settlements = res.data;
		});
		return () => {
			stale = true;
		};
	});
	const reopens = $derived(reopensSettled(settlements, value));
</script>

<div class="grid gap-2">
	<Label for={id}>{t('guests.field.from')}</Label>
	<Input {id} type="date" class="max-w-48" bind:value />
	<p class="text-sm text-muted-foreground">{t('guests.fromHint')}</p>
	<p class="text-sm text-destructive" role="status">
		{#if reopens}{t('guests.reopens')}{/if}
	</p>
</div>
