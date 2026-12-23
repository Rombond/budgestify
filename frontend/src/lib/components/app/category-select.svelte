<script lang="ts">
	import { tick } from 'svelte';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import {
		insertOption,
		optionTreeLabel,
		type Category,
		type CategoryOption
	} from '#lib/ledger/categories.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { looks } from '#lib/ledger/looks.svelte.js';
	import { request } from '#lib/ledger/request.js';

	/**
	 * The category picker of a form: the tree, and "New category…", which creates one in the same set and picks it
	 * without leaving the form.
	 */
	let {
		id,
		value = $bindable(''),
		options,
		householdId,
		empty,
		emptyDisabled = false,
		elsewhere,
		required = false,
		disabled = false,
		describedby,
		oncreated
	}: {
		id: string;
		value: string;
		options: CategoryOption[];
		/** The set new categories go to: this Household's, or the personal one. */
		householdId?: string;
		/** The label of "no category". */
		empty: string;
		emptyDisabled?: boolean;
		/** Set when the value is a category of another set: how to name it. */
		elsewhere?: string;
		required?: boolean;
		disabled?: boolean;
		describedby?: string;
		/** The parent's list, the new category in it (shown here either way). */
		oncreated?: (options: CategoryOption[]) => void;
	} = $props();

	const NEW = '\u0000new';

	// categories made here that the parent's list does not have yet
	let made = $state<{ householdId?: string; category: Category; parentId: string }[]>([]);
	const shown = $derived(
		made.reduce(
			(list, m) =>
				m.householdId !== householdId || list.some((o) => o.id === m.category.id)
					? list
					: insertOption(list, m.category, m.parentId),
			options
		)
	);

	let creating = $state(false);
	let name = $state('');
	let parentId = $state('');
	let kind = $state<Category['kind']>('expense');
	let error = $state('');
	let busy = $state(false);
	let select = $state<HTMLSelectElement>();

	async function pick(next: string) {
		if (next !== NEW) {
			value = next;
			return;
		}
		// the select goes back to its value; the panel takes over
		if (select) select.value = value;
		const current = shown.find((o) => o.id === value);
		parentId = current && current.depth === 0 ? current.id : '';
		name = '';
		error = '';
		creating = true;
		await tick();
		document.getElementById(`${id}-new-name`)?.focus();
	}

	async function create() {
		if (!name.trim() || busy) return;
		busy = true;
		error = '';
		const res = await request(
			api.POST('/categories', {
				body: {
					name: name.trim(),
					...(householdId ? { householdId } : {}),
					...(parentId ? { parentId } : { kind })
				}
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		made = [...made, { householdId, category: res.data, parentId }];
		void looks.load();
		oncreated?.(insertOption(options, res.data, parentId));
		creating = false;
		await tick();
		value = res.data.id;
		select?.focus();
	}
</script>

<select
	{id}
	bind:this={select}
	class={SELECT_CLASS}
	{required}
	disabled={disabled || busy}
	aria-describedby={describedby}
	bind:value={() => value, pick}
>
	<option value="" disabled={emptyDisabled}>{empty}</option>
	{#if elsewhere}<option {value}>{elsewhere}</option>{/if}
	{#each shown as c (c.id)}
		<option value={c.id}>{optionTreeLabel(c)}</option>
	{/each}
	<option value={NEW}>{t('categories.new')}</option>
</select>

{#if creating}
	<!-- inside the parent's form: no form of its own, Enter creates the category instead of sending the parent's -->
	<div
		class="flex w-full flex-col gap-3 rounded-lg bg-muted/50 p-3"
		role="group"
		aria-label={t('categories.new')}
	>
		<FormError message={error} />
		<Input
			id={`${id}-new-name`}
			maxlength={100}
			placeholder={t('categories.field.name')}
			aria-label={t('categories.field.name')}
			bind:value={name}
			onkeydown={(e: KeyboardEvent) => {
				if (e.key === 'Enter') {
					e.preventDefault();
					void create();
				} else if (e.key === 'Escape') creating = false;
			}}
		/>
		<select class={SELECT_CLASS} aria-label={t('categories.field.parent')} bind:value={parentId}>
			<option value="">{t('categories.topLevel')}</option>
			{#each shown as c (c.id)}
				<option value={c.id}>{optionTreeLabel(c)}</option>
			{/each}
		</select>
		{#if !parentId}
			<select class={SELECT_CLASS} aria-label={t('categories.field.kind')} bind:value={kind}>
				<option value="expense">{t('tx.kind.spending')}</option>
				<option value="income">{t('tx.kind.income')}</option>
			</select>
		{/if}
		<div class="flex gap-2">
			<Button type="button" size="sm" disabled={busy || !name.trim()} onclick={create}>
				{t('categories.create')}
			</Button>
			<Button type="button" size="sm" variant="ghost" onclick={() => (creating = false)}>
				{t('common.cancel')}
			</Button>
		</div>
	</div>
{/if}
