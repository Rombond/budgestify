<script lang="ts">
	import type { Snippet } from 'svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';

	/**
	 * One card of the home dashboard: a heading, a "see all" link (described by the heading),
	 * then a loading line, an error, or the content.
	 */
	let {
		id,
		title,
		href,
		loading,
		error,
		badge,
		children
	}: {
		id: string;
		title: string;
		href: string;
		loading: boolean;
		error: string;
		badge?: Snippet;
		children: Snippet;
	} = $props();
</script>

<Card.Root class="gap-4 rounded-2xl border-none shadow-sm" aria-labelledby={id} role="region">
	<Card.Header class="flex flex-row items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-center gap-x-2">
			<h2 {id} class="text-lg font-semibold">{title}</h2>
			{@render badge?.()}
		</div>
		<Button
			variant="ghost"
			size="sm"
			class="shrink-0 text-muted-foreground"
			{href}
			aria-describedby={id}
		>
			{t('home.seeAll')}<ChevronRightIcon aria-hidden="true" />
		</Button>
	</Card.Header>
	<Card.Content class="flex flex-col gap-3">
		{#if error}
			<FormError message={error} />
		{:else if loading}
			<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
		{:else}
			{@render children()}
		{/if}
	</Card.Content>
</Card.Root>
