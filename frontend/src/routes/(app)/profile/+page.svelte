<script lang="ts">
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<svelte:head>
	<title>{pageTitle(t('shell.profile'))}</title>
</svelte:head>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('shell.profile')}</h1>
<Card.Root class="rounded-2xl border-none shadow-sm">
	<Card.Content class="flex flex-col gap-1">
		<p class="text-xl font-semibold">{data.user.displayName}</p>
		<p class="text-muted-foreground">{data.user.login}</p>
		<Badge variant="secondary" class="mt-3">
			{data.user.isAdmin ? t('page.profile.admin') : t('page.profile.user')}
		</Badge>
	</Card.Content>
</Card.Root>
