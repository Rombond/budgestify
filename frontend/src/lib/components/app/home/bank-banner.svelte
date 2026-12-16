<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

	/** The User's Bank connections that need them: the figures below miss what these banks know. */
	let broken = $state<components['schemas']['BankConnection'][]>([]);

	// silent when it fails (no connector on this server): the banner only ever adds a warning
	void request(api.GET('/connections')).then((res) => {
		if (res.ok) broken = res.data.filter((c) => c.attention);
	});
</script>

{#each broken as c (c.id)}
	<div
		class="flex flex-wrap items-center gap-3 rounded-2xl bg-destructive/10 px-5 py-4 text-sm"
		role="status"
	>
		<TriangleAlertIcon class="size-5 shrink-0 text-destructive" aria-hidden="true" />
		<p class="min-w-0 flex-1">
			<span class="font-medium">{t(`home.bank.${c.attention!}`, { bank: c.institutionName })}</span>
			{#if c.lastSyncAt}
				{t('home.bank.since', { date: formatDate(c.lastSyncAt) })}
			{/if}
		</p>
		<Button size="sm" variant="outline" href={resolve('/(app)/settings/connections')}>
			{t('home.bank.fix')}
		</Button>
	</div>
{/each}
