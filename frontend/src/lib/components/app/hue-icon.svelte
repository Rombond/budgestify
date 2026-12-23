<script lang="ts">
	import type { Component } from 'svelte';
	import type { Hue } from '#lib/ledger/category-look.js';

	/** An icon on a soft tile of its hue. Decoration: the text beside it says the same. */
	let {
		icon: Icon,
		hue,
		size = 'md'
	}: { icon: Component; hue: Hue; size?: 'xs' | 'sm' | 'md' } = $props();
</script>

<span
	class={[
		'inline-flex shrink-0 items-center justify-center',
		size === 'md' && 'size-10 rounded-[10px] [&_svg]:size-5',
		size === 'sm' && 'size-8 rounded-[9px] [&_svg]:size-4',
		size === 'xs' && 'size-6 rounded-md [&_svg]:size-3.5'
	]}
	style:background-color="var(--hue-{hue})"
	style:color="var(--hue-{hue}-ink)"
	aria-hidden="true"
>
	<Icon />
</span>
