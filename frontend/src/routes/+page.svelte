<script lang="ts">
	import { api } from '#lib/api/client.js';
	import { i18n, LOCALES, t } from '#lib/i18n/index.svelte.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';

	const health = api.GET('/api/health').then(({ data, error }) => {
		if (!data) throw error ?? new Error('no data');
		return data;
	});
</script>

<svelte:head>
	<title>{t('app.name')}</title>
</svelte:head>

<main class="mx-auto flex min-h-svh max-w-md flex-col justify-center gap-6 p-4">
	<header class="space-y-1">
		<h1 class="text-3xl font-semibold">{t('app.name')}</h1>
		<p class="text-muted-foreground">{t('app.tagline')}</p>
	</header>

	<Card.Root>
		<Card.Header>
			<Card.Title>{t('health.title')}</Card.Title>
		</Card.Header>
		<Card.Content class="flex items-center gap-3">
			{#await health}
				<Badge variant="secondary">{t('health.checking')}</Badge>
			{:then h}
				<Badge>{t('health.ok')}</Badge>
				<span class="text-sm text-muted-foreground">
					{t('health.version', { version: h.version })}
				</span>
			{:catch}
				<Badge variant="destructive">{t('health.error')}</Badge>
			{/await}
		</Card.Content>
	</Card.Root>

	<label class="flex items-center gap-2 text-sm">
		{t('language.label')}
		<select
			class="rounded-md border bg-background px-2 py-1"
			value={i18n.locale}
			onchange={(e) => i18n.set(e.currentTarget.value)}
		>
			{#each LOCALES as l (l.code)}
				<option value={l.code}>{l.name}</option>
			{/each}
		</select>
	</label>
</main>
