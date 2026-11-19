<script lang="ts">
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	let { title, text }: { title: string; text: string } = $props();
</script>

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{title}</h1>
<Card.Root class="rounded-2xl border-none shadow-sm">
	<Card.Content class="flex flex-col items-start gap-3 py-10">
		<Badge variant="secondary">{t('page.soon')}</Badge>
		<p class="text-muted-foreground">{text}</p>
	</Card.Content>
</Card.Root>
