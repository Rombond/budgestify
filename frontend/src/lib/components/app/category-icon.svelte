<script lang="ts">
	import { looks } from '#lib/ledger/looks.svelte.js';
	import HueIcon from './hue-icon.svelte';

	/** The icon of a category; a question mark without one. */
	let { categoryId, size = 'md' }: { categoryId?: string | null; size?: 'xs' | 'sm' | 'md' } =
		$props();

	const look = $derived(looks.of(categoryId));
</script>

<HueIcon icon={look.icon} hue={look.hue} {size} />
