<script lang="ts">
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatMoney } from '#lib/i18n/format.js';
	import { t, type Key } from '#lib/i18n/index.svelte.js';
	import {
		draftToInput,
		goneCharges,
		emptyLine,
		emptyCategory,
		lineFromCharge,
		type DraftError,
		type LineDraft,
		type RecurringCharge,
		type ScenarioDraft,
		type ScenarioInput
	} from '#lib/budget/scenario.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { optionPath, type CategoryOption } from '#lib/ledger/categories.js';
	import { DATE_MAX, DATE_MIN } from '#lib/ledger/recurring.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';
	import { minorOf } from '#lib/ledger/money.js';
	import { untrack } from 'svelte';

	/**
	 * initial: the draft to start from (read once). charges: the Recurring charges the Scenario may remove or
	 * replace. categories: the Scenario's tree, for the category overrides. onsubmit: saves the body and returns an error message, or '' when saved.
	 */
	let {
		initial,
		charges,
		categories = [],
		householdId,
		currency,
		start,
		submitLabel,
		onsubmit
	}: {
		initial: ScenarioDraft;
		charges: RecurringCharge[];
		categories?: CategoryOption[];
		householdId?: string;
		currency: string;
		start: string;
		submitLabel: string;
		onsubmit: (body: ScenarioInput) => Promise<string>;
	} = $props();

	let draft = $state(untrack(() => structuredClone(initial)));
	let error = $state('');
	let busy = $state(false);

	const known = $derived(new Set(charges.map((c) => c.id)));
	// charges deleted, archived or moved since the Scenario was saved
	const gone = $derived(goneCharges(draft, known));

	const UNITS = ['day', 'week', 'month', 'year'] as const;
	const DAY_MODES = ['fixed', 'last_day', 'last_business_day'] as const;

	function toggleRemove(id: string, on: boolean) {
		draft.removeChargeIds = on
			? [...draft.removeChargeIds, id]
			: draft.removeChargeIds.filter((x) => x !== id);
	}

	function replaceWith(line: LineDraft, chargeId: string) {
		const c = charges.find((x) => x.id === chargeId);
		if (!c) {
			line.chargeId = '';
			return;
		}
		Object.assign(line, { ...lineFromCharge(c, decimalSeparator()), key: line.key });
	}

	function message(e: DraftError): string {
		const line = 'line' in e ? e.line + 1 : 0;
		return t(`budget.scenario.error.${e.field}` as Key, { line });
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const res = draftToInput(draft, { householdId, decimal: decimalSeparator(), known });
		if (!res.ok) {
			error = message(res.error);
			return;
		}
		busy = true;
		error = await onsubmit(res.body);
		busy = false;
	}
</script>

<form class="flex flex-col gap-6" onsubmit={submit}>
	<FormError message={error} />
	{#if gone.removals.length > 0 || gone.lines.length > 0}
		<Alert.Root>
			<TriangleAlertIcon />
			<Alert.Description>
				{t('budget.scenario.goneWarning', {
					removals: gone.removals.length,
					lines: gone.lines.length
				})}
			</Alert.Description>
		</Alert.Root>
	{/if}
	<div class="grid gap-2">
		<Label for="scn-name">{t('budget.scenario.name')}</Label>
		<Input id="scn-name" required maxlength={100} bind:value={draft.name} />
	</div>

	<fieldset class="flex flex-col gap-2">
		<legend class="mb-2 text-sm font-medium">{t('budget.scenario.remove')}</legend>
		{#if charges.length === 0}
			<p class="text-sm text-muted-foreground">{t('budget.scenario.noCharges')}</p>
		{:else}
			{#each charges as c (c.id)}
				<label class="flex items-center gap-2 text-sm">
					<input
						type="checkbox"
						checked={draft.removeChargeIds.includes(c.id)}
						disabled={draft.lines.some((l) => l.chargeId === c.id)}
						onchange={(e) => toggleRemove(c.id, e.currentTarget.checked)}
					/>
					<span class="flex-1">{c.name}</span>
					<span class="text-muted-foreground tabular-nums">
						{formatMoney(minorOf(c.amount), c.amount.currency)}
					</span>
				</label>
			{/each}
		{/if}
		{#each draft.removeChargeIds.filter((id) => !charges.some((c) => c.id === id)) as id (id)}
			<label class="flex items-center gap-2 text-sm text-muted-foreground">
				<input type="checkbox" checked onchange={() => toggleRemove(id, false)} />
				{t('budget.scenario.goneCharge')}
			</label>
		{/each}
	</fieldset>

	<fieldset class="flex flex-col gap-3">
		<legend class="mb-2 text-sm font-medium">{t('budget.scenario.lines')}</legend>
		{#each draft.lines as line, i (line.key)}
			<Card.Root class="gap-3 rounded-xl py-4 shadow-none">
				<Card.Content class="grid gap-3 px-4 sm:grid-cols-2">
					{#if gone.lines.includes(i)}
						<div class="flex flex-wrap items-center gap-2 text-sm text-destructive sm:col-span-2">
							<span class="flex-1">{t('budget.scenario.goneLine')}</span>
							<Button variant="outline" size="sm" onclick={() => (line.chargeId = '')}>
								{t('budget.scenario.makeNew')}
							</Button>
						</div>
					{/if}
					<div class="grid gap-1 sm:col-span-2">
						<Label for="l-rep-{line.key}">{t('budget.scenario.replaces')}</Label>
						<select
							id="l-rep-{line.key}"
							class={SELECT_CLASS}
							value={line.chargeId}
							onchange={(e) => replaceWith(line, e.currentTarget.value)}
						>
							<option value="">{t('budget.scenario.newLine')}</option>
							{#each charges as c (c.id)}
								<option
									value={c.id}
									disabled={draft.removeChargeIds.includes(c.id) ||
										draft.lines.some((l) => l !== line && l.chargeId === c.id)}
								>
									{c.name}
								</option>
							{/each}
						</select>
					</div>
					<div class="grid gap-1">
						<Label for="l-name-{line.key}">{t('budget.scenario.lineName')}</Label>
						<Input id="l-name-{line.key}" required maxlength={191} bind:value={line.name} />
					</div>
					<div class="grid gap-1">
						<Label for="l-kind-{line.key}">{t('budget.scenario.kind')}</Label>
						<select id="l-kind-{line.key}" class={SELECT_CLASS} bind:value={line.kind}>
							<option value="charge">{t('budget.scenario.kind.charge')}</option>
							<option value="income">{t('budget.scenario.kind.income')}</option>
						</select>
					</div>
					<div class="grid gap-1">
						<Label for="l-amount-{line.key}">{t('budget.scenario.amount')}</Label>
						<Input
							id="l-amount-{line.key}"
							inputmode="decimal"
							autocomplete="off"
							required
							bind:value={line.amount}
						/>
					</div>
					<div class="grid gap-1">
						<Label for="l-cur-{line.key}">{t('budget.scenario.currency')}</Label>
						<Input
							id="l-cur-{line.key}"
							required
							maxlength={3}
							class="uppercase"
							autocapitalize="characters"
							bind:value={line.currency}
						/>
					</div>
					<div class="grid gap-1">
						<Label for="l-every-{line.key}">{t('budget.scenario.every')}</Label>
						<div class="flex gap-2">
							<Input
								id="l-every-{line.key}"
								class="w-20"
								inputmode="numeric"
								required
								bind:value={line.every}
							/>
							<select
								class={SELECT_CLASS}
								aria-label={t('budget.scenario.unit')}
								bind:value={line.unit}
							>
								{#each UNITS as u (u)}
									<option value={u}>{t(`budget.scenario.unit.${u}`)}</option>
								{/each}
							</select>
						</div>
					</div>
					{#if line.unit === 'month' || line.unit === 'year'}
						<div class="grid gap-1">
							<Label for="l-day-{line.key}">{t('budget.scenario.dayMode')}</Label>
							<select id="l-day-{line.key}" class={SELECT_CLASS} bind:value={line.dayMode}>
								{#each DAY_MODES as d (d)}
									<option value={d}>{t(`budget.scenario.dayMode.${d}`)}</option>
								{/each}
							</select>
						</div>
					{/if}
					<div class="grid gap-1">
						<Label for="l-start-{line.key}">{t('budget.scenario.start')}</Label>
						<Input
							id="l-start-{line.key}"
							type="date"
							min={DATE_MIN}
							max={DATE_MAX}
							required
							bind:value={line.start}
						/>
					</div>
					<div class="grid gap-1">
						<Label for="l-ends-{line.key}">{t('budget.scenario.ends')}</Label>
						<select id="l-ends-{line.key}" class={SELECT_CLASS} bind:value={line.ends}>
							<option value="none">{t('budget.scenario.ends.none')}</option>
							<option value="end">{t('budget.scenario.ends.end')}</option>
							<option value="count">{t('budget.scenario.ends.count')}</option>
						</select>
					</div>
					{#if line.ends === 'end'}
						<div class="grid gap-1">
							<Label for="l-end-{line.key}">{t('budget.scenario.end')}</Label>
							<Input
								id="l-end-{line.key}"
								type="date"
								min={line.start || DATE_MIN}
								max={DATE_MAX}
								required
								bind:value={line.end}
							/>
						</div>
					{:else if line.ends === 'count'}
						<div class="grid gap-1">
							<Label for="l-count-{line.key}">{t('budget.scenario.count')}</Label>
							<Input id="l-count-{line.key}" inputmode="numeric" required bind:value={line.count} />
						</div>
					{/if}
					<div class="sm:col-span-2">
						<Button
							variant="ghost"
							size="sm"
							onclick={() => draft.lines.splice(i, 1)}
							aria-label={t('budget.scenario.removeLine', { line: i + 1 })}
						>
							{t('budget.scenario.deleteLine')}
						</Button>
					</div>
				</Card.Content>
			</Card.Root>
		{/each}
		<Button
			variant="outline"
			class="self-start"
			onclick={() => draft.lines.push(emptyLine(currency, start))}
		>
			{t('budget.scenario.addLine')}
		</Button>
	</fieldset>

	<fieldset class="flex flex-col gap-3">
		<legend class="mb-1 text-sm font-medium">{t('budget.scenario.categories')}</legend>
		<p class="text-sm text-muted-foreground">{t('budget.scenario.categoriesHint')}</p>
		{#each draft.categories as cat, i (cat.key)}
			<div class="grid gap-2 sm:grid-cols-[1fr_8rem_5rem_auto] sm:items-end">
				<div class="grid gap-1">
					<Label for="c-cat-{cat.key}">{t('budget.scenario.category')}</Label>
					<select id="c-cat-{cat.key}" class={SELECT_CLASS} bind:value={cat.categoryId}>
						<option value="" disabled>{t('budget.scenario.pickCategory')}</option>
						{#each categories as o (o.id)}
							<option value={o.id}>{optionPath(o)}</option>
						{/each}
					</select>
				</div>
				<div class="grid gap-1">
					<Label for="c-amt-{cat.key}">{t('budget.scenario.amount')}</Label>
					<Input
						id="c-amt-{cat.key}"
						inputmode="decimal"
						autocomplete="off"
						required
						bind:value={cat.amount}
					/>
				</div>
				<div class="grid gap-1">
					<Label for="c-cur-{cat.key}">{t('budget.scenario.currency')}</Label>
					<Input
						id="c-cur-{cat.key}"
						required
						maxlength={3}
						class="uppercase"
						autocapitalize="characters"
						bind:value={cat.currency}
					/>
				</div>
				<Button
					variant="ghost"
					size="sm"
					onclick={() => draft.categories.splice(i, 1)}
					aria-label={t('budget.scenario.removeCategory', { line: i + 1 })}
				>
					{t('budget.scenario.deleteLine')}
				</Button>
			</div>
		{/each}
		<Button
			variant="outline"
			class="self-start"
			onclick={() => draft.categories.push(emptyCategory(currency))}
		>
			{t('budget.scenario.addCategory')}
		</Button>
	</fieldset>

	<Button type="submit" class="self-start" disabled={busy}>{submitLabel}</Button>
</form>
