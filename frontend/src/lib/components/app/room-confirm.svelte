<script lang="ts">
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	type RoomStatus = components['schemas']['RoomStatus'];

	/** The inflows that may be contributions, to confirm one by one; and what an unconfirmed one could change. */
	let { status, onconfirmed }: { status: RoomStatus; onconfirmed: () => void } = $props();

	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	const couldExceed = $derived(
		Boolean(
			status.limit && status.withToConfirm && minorOf(status.withToConfirm) > minorOf(status.limit)
		)
	);
	let error = $state('');
	let busy = $state(false);

	async function confirm(p: RoomStatus['toConfirm'][number]) {
		busy = true;
		error = '';
		const res = await request(
			api.POST('/accounts/{accountId}/operations', {
				params: { path: { accountId: p.accountId } },
				body: { kind: 'contribution', date: p.date, amount: p.amount }
			})
		);
		busy = false;
		if (res.ok) onconfirmed();
		else error = res.message;
	}
</script>

{#if status.notReported && status.toConfirm.length === 0}
	<p class="text-sm text-muted-foreground">{t('room.notReported')}</p>
{/if}
{#if status.toConfirm.length > 0}
	<div class="flex flex-col gap-2 rounded-lg bg-muted/50 p-3 text-sm">
		<p class="font-medium">
			{t('room.toConfirm', {
				count: status.toConfirm.length,
				total: money(status.withToConfirm ?? status.used)
			})}
		</p>
		{#if couldExceed}<p class="text-destructive">{t('room.couldExceed')}</p>{/if}
		<FormError message={error} />
		<ul class="divide-y">
			{#each status.toConfirm as p (p.transactionId)}
				<li class="flex flex-wrap items-center gap-3 py-2">
					<span class="min-w-0 flex-1 truncate">
						{formatDate(`${p.date}T00:00:00`)} · {p.description || t('tx.title')}
					</span>
					<span class="tabular-nums">{money(p.amount)}</span>
					<Button size="sm" variant="outline" disabled={busy} onclick={() => confirm(p)}>
						{t('room.confirm')}
					</Button>
				</li>
			{/each}
		</ul>
		<p class="text-xs text-muted-foreground">{t('room.confirmHint')}</p>
	</div>
{/if}
