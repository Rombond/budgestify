<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import { looks } from '#lib/ledger/looks.svelte.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import HistoryList from '#lib/components/app/history-list.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { decimalSeparator, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { statusProgress, type CapNode } from '#lib/budget/caps.js';
	import { categoryLabel } from '#lib/ledger/categories.js';
	import type { AuditEntry } from '#lib/ledger/data.js';
	import { amountText, minorOf, parseAmount, toMoney, type Money } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	/**
	 * nodes: the flattened tree. currency: the tree's (absent for a personal tree with no Cap yet, then
	 * `fallbackCurrency` is offered). canEdit: Household admin, or the owner of a personal tree. names: for the
	 * history. onchange: reload after a Cap is set or removed.
	 */
	let {
		nodes,
		currency,
		canEdit,
		names,
		onchange
	}: {
		nodes: CapNode[];
		currency: string;
		canEdit: boolean;
		names: Map<string, string>;
		onchange: () => void | Promise<void>;
	} = $props();

	let editing = $state<string | null>(null);
	let amount = $state('');
	let error = $state('');
	let busy = $state(false);
	let confirmRemove = $state(false);
	let historyOf = $state<string | null>(null);
	let history = $state<AuditEntry[] | null>(null);
	let historyError = $state('');

	function edit(n: CapNode) {
		editing = n.id;
		error = '';
		amount = n.cap
			? amountText(minorOf(n.cap.amount), n.cap.amount.currency, decimalSeparator())
			: '';
		confirmRemove = false;
	}

	async function save(e: SubmitEvent, n: CapNode) {
		e.preventDefault();
		error = '';
		const minor = parseAmount(amount, currency, decimalSeparator());
		if (minor === null || minor < 0n) {
			error = t('budget.caps.error.amount');
			return;
		}
		busy = true;
		const res = await request(
			api.PUT('/budget/caps/{categoryId}', {
				params: { path: { categoryId: n.id } },
				body: { amount: toMoney(minor, currency) }
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('budget.caps.saved'));
		editing = null;
		await onchange();
	}

	async function remove(n: CapNode) {
		confirmRemove = false;
		busy = true;
		const res = await request(
			api.DELETE('/budget/caps/{categoryId}', { params: { path: { categoryId: n.id } } })
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('budget.caps.removed'));
		editing = null;
		await onchange();
	}

	async function toggleHistory(n: CapNode) {
		if (historyOf === n.id) {
			historyOf = null;
			return;
		}
		historyOf = n.id;
		history = null;
		historyError = '';
		const res = await request(
			api.GET('/budget/caps/{categoryId}/history', { params: { path: { categoryId: n.id } } })
		);
		if (historyOf !== n.id) return;
		if (res.ok) history = res.data;
		else historyError = res.message;
	}
	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
</script>

<ul class="divide-y 2xl:columns-2 2xl:gap-10 2xl:[&>*]:break-inside-avoid">
	{#each nodes as n (n.id)}
		{@const p = n.status ? statusProgress(n.status) : null}
		<li class="flex flex-col gap-2 py-3" style:padding-left="{n.depth * 1.25}rem">
			<div class="flex flex-wrap items-center gap-2">
				<!-- with a Cap, the figures and buttons go under the name on a phone -->
				<span
					class={['flex min-w-0 flex-1 items-center gap-2.5', n.status && 'basis-full sm:basis-0']}
				>
					<CategoryIcon categoryId={n.id} size="sm" />
					<span class={['truncate', n.depth === 0 && 'font-medium']}>{categoryLabel(n.cat)}</span>
				</span>
				{#if n.status}
					{#if p?.over}<Badge variant="destructive">{t('budget.caps.over')}</Badge>{/if}
					<span class="mr-auto text-sm tabular-nums sm:mr-0">
						{t('budget.caps.spentOf', {
							spent: money(n.status.spent),
							cap: money(n.status.cap)
						})}
					</span>
				{:else if !canEdit}
					<span class="text-sm text-muted-foreground">{t('budget.caps.none')}</span>
				{/if}
				{#if canEdit && editing !== n.id}
					<Button
						variant="ghost"
						size="sm"
						aria-label={n.cap
							? t('budget.caps.editFor', { name: categoryLabel(n.cat) })
							: t('budget.caps.setFor', { name: categoryLabel(n.cat) })}
						onclick={() => edit(n)}
					>
						{n.cap ? t('budget.caps.edit') : t('budget.caps.set')}
					</Button>
				{/if}
				{#if n.cap}
					<Button
						variant="ghost"
						size="sm"
						aria-expanded={historyOf === n.id}
						aria-label={t('budget.caps.historyFor', { name: categoryLabel(n.cat) })}
						onclick={() => toggleHistory(n)}
					>
						{t('budget.caps.history')}
					</Button>
				{/if}
			</div>
			{#if n.status && p}
				<div
					class="h-2 overflow-hidden rounded-full bg-muted"
					role="progressbar"
					aria-label={t('budget.caps.progress', { name: categoryLabel(n.cat) })}
					aria-valuemin={0}
					aria-valuemax={100}
					aria-valuenow={p.percent}
				>
					<div
						class="h-full rounded-full"
						style:background-color="var(--hue-{p.over ? 'red' : looks.of(n.id).hue}-solid)"
						style:width="{p.percent}%"
					></div>
				</div>
				<p class={['text-xs tabular-nums', p.over ? 'text-destructive' : 'text-muted-foreground']}>
					{p.over
						? t('budget.caps.overBy', {
								amount: formatMoney(-minorOf(n.status.remaining), n.status.remaining.currency)
							})
						: t('budget.caps.remaining', {
								amount: money(n.status.remaining)
							})}
				</p>
			{/if}
			{#if editing === n.id}
				<form class="flex flex-col gap-2" onsubmit={(e) => save(e, n)}>
					<FormError message={error} />
					<div class="flex flex-wrap items-end gap-2">
						<label class="grid flex-1 gap-1 text-sm">
							<span>{t('budget.caps.amount', { currency })}</span>
							<Input
								inputmode="decimal"
								autocomplete="off"
								required
								aria-label={t('budget.caps.amountFor', { name: categoryLabel(n.cat), currency })}
								bind:value={amount}
							/>
						</label>
						<Button type="submit" disabled={busy}>{t('common.save')}</Button>
						{#if n.cap && !confirmRemove}
							<Button variant="destructive" disabled={busy} onclick={() => (confirmRemove = true)}>
								{t('budget.caps.remove')}
							</Button>
						{/if}
						<Button variant="ghost" onclick={() => (editing = null)}>{t('common.cancel')}</Button>
					</div>
					{#if n.cap && confirmRemove}
						<div class="flex flex-wrap items-center gap-2 text-sm">
							<span class="flex-1">
								{t('budget.caps.confirmRemove', { name: categoryLabel(n.cat) })}
							</span>
							<Button variant="destructive" size="sm" disabled={busy} onclick={() => remove(n)}>
								{t('budget.caps.remove')}
							</Button>
							<Button variant="ghost" size="sm" onclick={() => (confirmRemove = false)}>
								{t('common.cancel')}
							</Button>
						</div>
					{/if}
				</form>
			{/if}
			{#if historyOf === n.id}
				<FormError message={historyError} />
				{#if history}
					<HistoryList entries={history} {names} />
				{:else if !historyError}
					<p class="text-sm text-muted-foreground">{t('common.loading')}</p>
				{/if}
			{/if}
		</li>
	{/each}
</ul>
