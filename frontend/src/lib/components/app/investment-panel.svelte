<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import OperationForm from '#lib/components/app/operation-form.svelte';
	import PositionsTable from '#lib/components/app/positions-table.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t, type Key } from '#lib/i18n/index.svelte.js';
	import type { Account } from '#lib/ledger/data.js';
	import { minorOf } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import type { components } from '#lib/api/schema.js';
	import { formatRatio, localeDecimal } from '#lib/portfolio/format.js';
	import { conflictMessage } from '#lib/portfolio/messages.js';
	import type { Operation, Security } from '#lib/portfolio/operation.js';
	import { decimalSeparator } from '#lib/i18n/format.js';

	type Valuation = components['schemas']['Valuation'];

	/** The Positions and Operations of an investment Account; nothing can be recorded on an archived one. */
	let { account, onchange }: { account: Account; onchange?: () => void } = $props();

	let valuation = $state<Valuation | null>(null);
	let operations = $state<Operation[] | null>(null);
	let error = $state('');
	let formError = $state('');
	let mode = $state<'closed' | 'new' | { edit: Operation }>('closed');
	let confirming = $state('');
	let busy = $state(false);
	let known = $state(new Map<string, Security>());

	const fed = $derived(valuation?.positionsSource === 'connector');
	const movesPositions = (op: Operation) => ['buy', 'sell', 'split'].includes(op.kind);
	const editing = $derived(typeof mode === 'object' ? mode.edit : null);
	const decimal = decimalSeparator();
	const nameOf = (op: Operation) => op.security?.symbol ?? '';
	const rowLabel = (op: Operation) =>
		[t(`invest.op.kind.${op.kind}` as Key), nameOf(op), formatDate(`${op.date}T00:00:00`)]
			.filter(Boolean)
			.join(' ');

	function remember(list: Security[]) {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- built here, then assigned whole
		const next = new Map(known);
		for (const s of list) next.set(s.id, s);
		known = next;
	}

	async function load(id: string, isStale: () => boolean) {
		const path = { params: { path: { accountId: id } } };
		const [val, ops] = await Promise.all([
			request(api.GET('/accounts/{accountId}/portfolio', path)),
			request(api.GET('/accounts/{accountId}/operations', path))
		]);
		if (isStale()) return;
		const failed = [val, ops].find((r) => !r.ok);
		error = failed && !failed.ok ? failed.message : '';
		if (val.ok) {
			valuation = val.data;
			remember(val.data.positions.map((p) => p.security));
		}
		if (ops.ok) {
			operations = [...ops.data].reverse();
			remember(ops.data.flatMap((o) => (o.security ? [o.security] : [])));
		}
	}

	$effect(() => {
		const id = account.id;
		let stale = false;
		valuation = null;
		operations = null;
		mode = 'closed';
		const g = ++generation;
		void load(id, () => stale || g !== generation);
		return () => {
			stale = true;
		};
	});

	// bumped by every load, so an older answer never overwrites a newer one
	let generation = 0;
	async function reload() {
		const g = ++generation;
		await load(account.id, () => g !== generation);
		// the Account's balance in the page header follows its Operations
		onchange?.();
	}

	async function remove(op: Operation) {
		busy = true;
		formError = '';
		const res = await request(
			api.DELETE('/accounts/{accountId}/operations/{operationId}', {
				params: { path: { accountId: account.id, operationId: op.id } }
			})
		);
		busy = false;
		confirming = '';
		if (!res.ok) {
			formError = conflictMessage(res);
			return;
		}
		if (editing?.id === op.id) mode = 'closed';
		toast.success(t('invest.op.deleted'));
		await reload();
	}

	function amountOf(op: Operation): string {
		if (op.kind === 'buy' || op.kind === 'sell') {
			return `${localeDecimal(op.quantity, decimal)} × ${localeDecimal(op.price, decimal)} = ${formatMoney(minorOf(op.amount), op.amount.currency)}`;
		}
		if (op.kind === 'split') return `× ${localeDecimal(op.quantity, decimal)}`;
		return formatMoney(minorOf(op.amount), op.amount.currency);
	}
</script>

<section class="mt-8 space-y-3">
	<h2 class="text-lg font-semibold">{t('invest.positions')}</h2>
	<FormError message={error} />
	{#if valuation === null}
		<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
	{:else if valuation.positions.length === 0 && !fed}
		<p class="text-sm text-muted-foreground">{t('invest.noPositions')}</p>
	{:else}
		<dl class="grid grid-cols-1 gap-3 rounded-xl bg-card p-4 ring-1 ring-border sm:grid-cols-3">
			<div>
				<dt class="text-xs text-muted-foreground">{t('invest.col.value')}</dt>
				<dd class="font-semibold tabular-nums">
					{formatMoney(minorOf(valuation.value), valuation.currency)}
				</dd>
			</div>
			<div>
				<dt class="text-xs text-muted-foreground">{t('invest.col.gain')}</dt>
				<dd
					class="font-semibold tabular-nums {minorOf(valuation.gain) < 0n
						? 'text-destructive'
						: 'text-positive'}"
				>
					{formatMoney(minorOf(valuation.gain), valuation.currency)}
				</dd>
			</div>
			<div>
				<dt class="text-xs text-muted-foreground">{t('invest.col.return')}</dt>
				<dd class="font-semibold tabular-nums">{formatRatio(valuation.simpleReturn) || '–'}</dd>
			</div>
		</dl>
		<PositionsTable {valuation} />
		<p class="text-xs text-muted-foreground">{t('invest.simpleReturn')}</p>
	{/if}
</section>

<section class="mt-8 space-y-3">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<h2 class="text-lg font-semibold">{t('invest.operations')}</h2>
		{#if !account.archived && mode === 'closed'}
			<Button onclick={() => (mode = 'new')}>{t('invest.op.new')}</Button>
		{/if}
	</div>
	{#if account.archived}
		<p class="text-sm text-muted-foreground">{t('invest.op.archived')}</p>
	{/if}
	<FormError message={formError} />
	{#if !account.archived && mode !== 'closed'}
		{#key editing?.id ?? 'new'}
			<OperationForm
				{account}
				{known}
				{editing}
				{fed}
				onfound={remember}
				ondone={async () => {
					mode = 'closed';
					await reload();
				}}
				oncancel={() => (mode = 'closed')}
			/>
		{/key}
	{/if}
	{#if operations === null}
		<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
	{:else if operations.length === 0}
		<p class="text-sm text-muted-foreground">{t('invest.noOperations')}</p>
	{:else}
		<ul class="divide-y rounded-xl bg-card ring-1 ring-border">
			{#each operations as op (op.id)}
				<li class="flex flex-wrap items-center gap-x-3 gap-y-1 px-5 py-3 text-sm">
					<span class="w-24 text-muted-foreground">{formatDate(`${op.date}T00:00:00`)}</span>
					<span class="font-medium">{t(`invest.op.kind.${op.kind}` as Key)}</span>
					<span class="min-w-0 flex-1 truncate">
						{nameOf(op)}
					</span>
					<span class="tabular-nums">{amountOf(op)}</span>
					{#if op.externalId}
						<span class="text-muted-foreground">{t('invest.source.connector')}</span>
					{:else if !account.archived}
						{#if confirming === op.id}
							<span>{t('invest.op.confirmDelete')}</span>
							<Button size="sm" variant="destructive" disabled={busy} onclick={() => remove(op)}>
								{t('invest.op.delete')}
							</Button>
							<Button size="sm" variant="ghost" onclick={() => (confirming = '')}>
								{t('common.cancel')}
							</Button>
						{:else}
							{#if !(fed && movesPositions(op))}
								<Button
									size="sm"
									variant="ghost"
									aria-label={t('invest.op.edit.row', { label: rowLabel(op) })}
									onclick={() => (mode = { edit: op })}
								>
									{t('invest.op.edit')}
								</Button>
							{/if}
							<Button
								size="sm"
								variant="ghost"
								aria-label={t('invest.op.delete.row', { label: rowLabel(op) })}
								onclick={() => (confirming = op.id)}
							>
								{t('invest.op.delete')}
							</Button>
						{/if}
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
</section>
