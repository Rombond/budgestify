<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';
	import { announceUndo, undoRun } from '#lib/ledger/runs.js';
	import type { CategorisationRun } from '#lib/ledger/review.js';
	import HistoryIcon from '@lucide/svelte/icons/history';

	/** The drawer of the User's recent Categorisation runs, each undoable once. */
	let { onundone, version = 0 }: { onundone: () => void; version?: number } = $props();

	let open = $state(false);
	let runs = $state<CategorisationRun[] | null>(null);
	let error = $state('');
	let busy = $state('');

	async function load() {
		error = '';
		const res = await request(api.GET('/categorisation/runs'));
		if (res.ok) runs = res.data;
		else error = res.message;
	}

	// (re)loaded whenever the drawer opens, or a run was made meanwhile
	$effect(() => {
		void version;
		if (open) void load();
	});

	async function undo(id: string) {
		busy = id;
		const res = await undoRun(id);
		busy = '';
		if (res.ok) {
			announceUndo(res.data);
			onundone();
			await load();
		} else toast.error(res.message);
	}

	const when = (r: CategorisationRun) =>
		formatDate(new Date(r.createdAt), { dateStyle: 'medium', timeStyle: 'short' });
</script>

<Sheet.Root bind:open>
	<Sheet.Trigger>
		{#snippet child({ props })}
			<Button variant="outline" {...props}>
				<HistoryIcon aria-hidden="true" />{t('review.runs.open')}
			</Button>
		{/snippet}
	</Sheet.Trigger>
	<Sheet.Content>
		<Sheet.Header>
			<Sheet.Title>{t('review.runs.title')}</Sheet.Title>
			<Sheet.Description>{t('review.runs.hint')}</Sheet.Description>
		</Sheet.Header>
		<div class="flex flex-col gap-3 overflow-y-auto px-4 pb-4">
			<FormError message={error} />
			{#if runs === null && !error}
				<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
			{:else if runs && runs.length === 0}
				<p class="text-sm text-muted-foreground">{t('review.runs.empty')}</p>
			{:else if runs}
				<ul class="flex flex-col divide-y">
					{#each runs as r (r.id)}
						<li class="flex items-center justify-between gap-3 py-3">
							<div class="flex min-w-0 flex-col gap-0.5">
								<span class="font-medium">
									{r.kind === 'match_past'
										? t('review.runs.kind.matchPast')
										: r.kind === 'auto'
											? t('review.runs.kind.auto')
											: t(`review.runs.mode.${r.mode}`)}
								</span>
								<span class="text-sm">{t('review.done', { count: r.categorised })}</span>
								<span class="text-xs text-muted-foreground">
									{when(r)}{#if r.undoneAt}
										· {t('review.runs.undone')}{/if}
								</span>
							</div>
							{#if !r.undoneAt}
								<Button
									variant="outline"
									size="sm"
									disabled={busy !== ''}
									onclick={() => undo(r.id)}
								>
									{t('review.undo')}
								</Button>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
