<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.js';
	import HouseIcon from '@lucide/svelte/icons/house';
</script>

<span class="inline-flex items-center gap-2.5">
	<span
		class="inline-flex size-8.5 items-center justify-center rounded-[9px] bg-brand text-white"
		aria-hidden="true"
	>
		<HouseIcon class="size-5" />
	</span>
	<span class="text-xl font-bold tracking-tight">{t('app.name')}</span>
</span>
