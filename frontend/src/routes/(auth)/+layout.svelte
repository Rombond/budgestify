<script lang="ts">
	import AppLogo from '#lib/components/app/app-logo.svelte';
	import HouseScene from '#lib/components/app/home/house-scene.svelte';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
</script>

<main
	id="main"
	class="mx-auto flex min-h-svh w-full max-w-sm flex-col justify-center gap-8 px-4 py-10 sm:max-w-md"
>
	<div class="relative h-52 overflow-hidden rounded-xl"><HouseScene compact /></div>
	<AppLogo />
	{@render children()}
</main>
