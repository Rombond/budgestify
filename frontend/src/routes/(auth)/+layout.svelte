<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
</script>

<main
	id="main"
	class="mx-auto flex min-h-svh w-full max-w-sm flex-col justify-center gap-8 px-4 py-10 sm:max-w-md"
>
	<div class="flex items-center gap-2">
		<span class="size-3 rounded-full bg-primary" aria-hidden="true"></span>
		<span class="text-lg font-semibold tracking-tight">{t('app.name')}</span>
	</div>
	{@render children()}
</main>
