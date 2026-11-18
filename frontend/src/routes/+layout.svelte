<script lang="ts">
	import './layout.css';
	import { i18n } from '#lib/i18n/index.svelte.js';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	i18n.init();
</script>

{@render children()}
