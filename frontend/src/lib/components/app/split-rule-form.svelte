<script lang="ts">
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatMoney } from '#lib/i18n/format.js';
	import { t, type Key } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { amountPlaceholder, parseAmount } from '#lib/ledger/money.js';
	import {
		buildRule,
		draftOf,
		namedIds,
		parsePercent,
		percentText,
		type Participant,
		type SplitKind,
		type SplitRule
	} from '#lib/sharing/split.js';

	let {
		participants,
		rule,
		kinds,
		allowSubset,
		currency,
		total,
		withDate = false,
		submitLabel,
		busy = false,
		error = '',
		onsubmit
	}: {
		/** Members and Guests the rule may name. */
		participants: Participant[];
		/** The rule to start from; null starts equal across everyone. */
		rule: SplitRule | null;
		kinds: SplitKind[];
		/** Whether equal and income-proportional may name only some of the Members. */
		allowSubset: boolean;
		/** The line's currency and amount (positive minor units): exact amounts need them. */
		currency?: string;
		total?: bigint;
		/** Ask the date the rule takes effect from (the default rule). */
		withDate?: boolean;
		submitLabel: string;
		busy?: boolean;
		error?: string;
		onsubmit: (rule: SplitRule, effectiveFrom?: string) => void;
	} = $props();

	const decimal = decimalSeparator();
	// the form starts from the props once; the parent restarts it (with {#key}) to follow a new rule
	const start = (() => {
		const ids = participants.map((p) => p.id);
		// someone the rule still names who is no longer offered (a former Member) is dropped when saving
		const former = namedIds(rule).filter((id) => !ids.includes(id)).length;
		return { draft: draftOf(rule, ids, decimal), former };
	})();
	let draft = $state(start.draft);
	let effectiveFrom = $state('');
	let localError = $state('');

	const shown = $derived(participants);
	const percentSum = $derived(
		shown.reduce((sum, p) => sum + (parsePercent(draft.percents[p.id] ?? '') ?? 0), 0)
	);
	const amountSum = $derived(
		currency
			? shown.reduce(
					(sum, p) => sum + (parseAmount(draft.amounts[p.id] ?? '', currency, decimal) ?? 0n),
					0n
				)
			: 0n
	);

	function toggle(id: string, on: boolean) {
		draft.selected = on ? [...draft.selected, id] : draft.selected.filter((x) => x !== id);
	}

	function submit(e: SubmitEvent) {
		e.preventDefault();
		const built = buildRule(draft, {
			participants: participants.map((p) => p.id),
			currency,
			total,
			allowSubset,
			decimal
		});
		if (!built.ok) {
			localError = t(built.error);
			return;
		}
		localError = '';
		onsubmit(built.rule, withDate && effectiveFrom ? effectiveFrom : undefined);
	}
</script>

<form class="flex flex-col gap-4" onsubmit={submit}>
	<FormError message={localError || error} />
	{#if start.former > 0}
		<p class="text-sm text-muted-foreground">{t('split.formerDropped', { count: start.former })}</p>
	{/if}
	<div class="grid gap-4 sm:grid-cols-2">
		<div class="grid gap-2">
			<Label for="split-kind">{t('split.field.kind')}</Label>
			<select id="split-kind" class={SELECT_CLASS} bind:value={draft.kind}>
				{#each kinds as k (k)}
					<option value={k}>{t(`split.kind.${k}` as Key)}</option>
				{/each}
			</select>
		</div>
		{#if withDate}
			<div class="grid gap-2">
				<Label for="split-from">{t('split.field.effectiveFrom')}</Label>
				<Input id="split-from" type="date" bind:value={effectiveFrom} />
			</div>
		{/if}
	</div>

	{#if draft.kind === 'equal' || draft.kind === 'income_proportional'}
		<p class="text-sm text-muted-foreground">{t(`split.hint.${draft.kind}` as Key)}</p>
		{#if allowSubset}
			<fieldset class="grid gap-2">
				<legend class="mb-1 text-sm font-medium">{t('split.field.members')}</legend>
				{#each shown as p (p.id)}
					<label class="flex items-center gap-2 text-sm">
						<input
							type="checkbox"
							checked={draft.selected.includes(p.id)}
							onchange={(e) => toggle(p.id, e.currentTarget.checked)}
						/>
						{p.name}
						{#if p.guest}<span class="text-muted-foreground">({t('split.guest')})</span>{/if}
					</label>
				{/each}
			</fieldset>
		{/if}
	{:else if draft.kind === 'fixed_shares'}
		<fieldset class="grid gap-2">
			<legend class="mb-1 text-sm font-medium">{t('split.field.percents')}</legend>
			{#each shown as p (p.id)}
				<div class="grid grid-cols-[1fr_6rem] items-center gap-3">
					<Label for={`pct-${p.id}`}>{p.name}</Label>
					<div class="flex items-center gap-1">
						<Input
							id={`pct-${p.id}`}
							inputmode="decimal"
							placeholder="0"
							bind:value={draft.percents[p.id]}
						/>
						<span class="text-sm text-muted-foreground">%</span>
					</div>
				</div>
			{/each}
			<p
				class="text-sm {percentSum === 10000 ? 'text-muted-foreground' : 'text-destructive'}"
				aria-live="polite"
			>
				{t('split.percentTotal', { total: percentText(percentSum, decimal) })}
			</p>
		</fieldset>
	{:else if currency}
		<fieldset class="grid gap-2">
			<legend class="mb-1 text-sm font-medium">{t('split.field.amounts')}</legend>
			{#each shown as p (p.id)}
				<div class="grid grid-cols-[1fr_8rem] items-center gap-3">
					<Label for={`amt-${p.id}`}>{p.name}</Label>
					<Input
						id={`amt-${p.id}`}
						inputmode="decimal"
						placeholder={amountPlaceholder(currency, decimalSeparator())}
						bind:value={draft.amounts[p.id]}
					/>
				</div>
			{/each}
			<p
				class="text-sm {amountSum === total ? 'text-muted-foreground' : 'text-destructive'}"
				aria-live="polite"
			>
				{t('split.amountTotal', {
					total: formatMoney(amountSum, currency),
					expected: formatMoney(total ?? 0n, currency)
				})}
			</p>
		</fieldset>
	{/if}

	<Button type="submit" disabled={busy}>{submitLabel}</Button>
</form>
