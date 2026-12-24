<script lang="ts">
	import PencilIcon from '@lucide/svelte/icons/pencil';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import Trash2Icon from '@lucide/svelte/icons/trash-2';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { operations } from '#lib/api/schema.js';
	import CategoryIcon from '#lib/components/app/category-icon.svelte';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import {
		flattenCategories,
		optionLabel,
		optionTreeLabel,
		type Category,
		type CategoryOption
	} from '#lib/ledger/categories.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { looks } from '#lib/ledger/looks.svelte.js';
	import { households } from '#lib/ledger/household.svelte.js';
	import { request } from '#lib/ledger/request.js';

	type Usage = operations['getCategoryUsage']['responses']['200']['content']['application/json'];

	// the picked Household's categories, or the personal ones
	const household = $derived(households.selected);
	let options = $state<CategoryOption[] | null>(null);
	let error = $state('');
	let version = $state(0);

	$effect(() => {
		void version;
		if (!households.loaded) return;
		const householdId = household?.id;
		let stale = false;
		void request(
			api.GET('/categories', { params: { query: householdId ? { householdId } : {} } })
		).then((res) => {
			if (stale) return;
			if (res.ok) options = flattenCategories(res.data);
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});

	/** What is being done: adding under a category ('' for the top level), editing one or deleting one. */
	let action = $state<{ kind: 'add' | 'edit' | 'delete'; id: string } | null>(null);
	let form = $state({ name: '', parentId: '', kind: 'expense' as Category['kind'] });
	let formError = $state('');
	let busy = $state(false);
	let usage = $state<Usage | null>(null);

	const parentOf = (o: CategoryOption) =>
		options?.slice(0, options.indexOf(o)).findLast((p) => p.depth === o.depth - 1)?.id ?? '';
	/** The category and everything under it: it cannot move there. */
	function subtree(o: CategoryOption): Set<string> {
		const list = options ?? [];
		const at = list.indexOf(o);
		const end = list.findIndex((x, i) => i > at && x.depth <= o.depth);
		return new Set(list.slice(at, end < 0 ? undefined : end).map((x) => x.id));
	}
	const hasChildren = (o: CategoryOption) => subtree(o).size > 1;

	function add(parentId: string) {
		form = { name: '', parentId, kind: 'expense' };
		formError = '';
		action = { kind: 'add', id: parentId };
	}

	function edit(o: CategoryOption) {
		form = { name: optionLabel(o), parentId: parentOf(o), kind: o.kind };
		formError = '';
		action = { kind: 'edit', id: o.id };
	}

	async function askDelete(o: CategoryOption) {
		formError = '';
		usage = null;
		action = { kind: 'delete', id: o.id };
		const res = await request(
			api.GET('/categories/{categoryId}/usage', { params: { path: { categoryId: o.id } } })
		);
		if (action?.kind !== 'delete' || action.id !== o.id) return;
		if (res.ok) usage = res.data;
		else formError = res.message;
	}

	function done(message: string) {
		toast.success(message);
		action = null;
		version++;
		void looks.load();
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!action) return;
		busy = true;
		formError = '';
		const body = {
			name: form.name.trim(),
			...(form.parentId ? { parentId: form.parentId } : { kind: form.kind })
		};
		const res =
			action.kind === 'add'
				? await request(
						api.POST('/categories', {
							body: { ...body, ...(household ? { householdId: household.id } : {}) }
						})
					)
				: await request(
						api.PUT('/categories/{categoryId}', {
							params: { path: { categoryId: action.id } },
							body
						})
					);
		busy = false;
		if (res.ok) done(t('categories.saved'));
		else formError = res.status === 403 ? t('categories.error.capped') : res.message;
	}

	async function remove(o: CategoryOption) {
		busy = true;
		formError = '';
		const res = await request(
			api.DELETE('/categories/{categoryId}', { params: { path: { categoryId: o.id } } })
		);
		busy = false;
		if (res.ok) done(t('categories.deleted'));
		else formError = res.status === 403 ? t('categories.error.capped') : res.message;
	}
</script>

<svelte:head>
	<title>{pageTitle(t('categories.title'))}</title>
</svelte:head>

{#snippet editor(o: CategoryOption | null)}
	{@const inside = o && action?.kind === 'edit' ? subtree(o) : null}
	<form class="flex flex-col gap-3 bg-muted/50 px-5 py-4" onsubmit={save}>
		<FormError message={formError} />
		<div class="grid gap-3 sm:grid-cols-2">
			<div class="grid gap-2">
				<Label for="cat-name">{t('categories.field.name')}</Label>
				<Input id="cat-name" required maxlength={100} autofocus bind:value={form.name} />
			</div>
			<div class="grid gap-2">
				<Label for="cat-parent">{t('categories.field.parent')}</Label>
				<select id="cat-parent" class={SELECT_CLASS} bind:value={form.parentId}>
					<option value="">{t('categories.topLevel')}</option>
					{#each options ?? [] as p (p.id)}
						{#if !inside?.has(p.id)}<option value={p.id}>{optionTreeLabel(p)}</option>{/if}
					{/each}
				</select>
			</div>
			{#if !form.parentId}
				<div class="grid gap-2">
					<Label for="cat-kind">{t('categories.field.kind')}</Label>
					<select id="cat-kind" class={SELECT_CLASS} bind:value={form.kind}>
						<option value="expense">{t('tx.kind.spending')}</option>
						<option value="income">{t('tx.kind.income')}</option>
					</select>
				</div>
			{/if}
		</div>
		<div class="flex gap-2">
			<Button type="submit" size="sm" disabled={busy || !form.name.trim()}>
				{t('common.save')}
			</Button>
			<Button type="button" size="sm" variant="ghost" onclick={() => (action = null)}>
				{t('common.cancel')}
			</Button>
		</div>
	</form>
{/snippet}

<header class="mb-6 flex flex-wrap items-end justify-between gap-3">
	<div>
		<h1 class="text-3xl font-semibold tracking-tight">{t('categories.title')}</h1>
		<p class="text-muted-foreground">
			{household
				? t('categories.scope.household', { name: household.name })
				: t('categories.scope.personal')}
		</p>
	</div>
	<Button onclick={() => add('')}>{t('categories.add')}</Button>
</header>

<FormError message={error} />

{#if options}
	<Card.Root
		class="gap-0 divide-y overflow-hidden py-0 xl:block xl:columns-2 xl:gap-0 xl:[&>*]:break-inside-avoid"
	>
		{#if action?.kind === 'add' && action.id === ''}{@render editor(null)}{/if}
		{#each options as o (o.id)}
			{@const name = optionLabel(o)}
			<div>
				<div
					class="flex flex-wrap items-center gap-1 py-2 pr-3 sm:gap-2"
					style:padding-left="{1.25 + o.depth * 1.5}rem"
				>
					<CategoryIcon categoryId={o.id} size="sm" />
					<span class={['min-w-0 flex-1 truncate', o.depth === 0 && 'font-medium']}>
						{name}
						{#if o.depth === 0 && o.kind === 'income'}
							<Badge variant="secondary" class="ml-1">{t('tx.kind.income')}</Badge>
						{/if}
					</span>
					<Button
						size="sm"
						variant="ghost"
						aria-label={t('categories.addUnder', { name })}
						onclick={() => add(o.id)}
					>
						<PlusIcon class="sm:hidden" aria-hidden="true" />
						<span class="hidden sm:inline">{t('categories.addShort')}</span>
					</Button>
					<Button
						size="sm"
						variant="ghost"
						aria-label={t('categories.editLabel', { name })}
						onclick={() => edit(o)}
					>
						<PencilIcon class="sm:hidden" aria-hidden="true" />
						<span class="hidden sm:inline">{t('categories.edit')}</span>
					</Button>
					<Button
						size="sm"
						variant="ghost"
						disabled={hasChildren(o)}
						title={hasChildren(o) ? t('categories.hasChildren') : undefined}
						aria-label={t('categories.deleteLabel', { name })}
						onclick={() => askDelete(o)}
					>
						<Trash2Icon class="sm:hidden" aria-hidden="true" />
						<span class="hidden sm:inline">{t('categories.delete')}</span>
					</Button>
				</div>
				{#if action?.id === o.id}
					{#if action.kind === 'delete'}
						<div class="flex flex-col gap-3 bg-muted/50 px-5 py-4 text-sm" role="alert">
							<FormError message={formError} />
							{#if usage}
								<p class="font-medium">{t('categories.confirmDelete', { name })}</p>
								<ul class="list-disc pl-5 text-muted-foreground">
									<li>{t('categories.usage.transactions', { count: usage.transactions })}</li>
									{#if usage.recurringCharges}
										<li>{t('categories.usage.charges', { count: usage.recurringCharges })}</li>
									{/if}
									{#if usage.rules}
										<li>{t('categories.usage.rules', { count: usage.rules })}</li>
									{/if}
									{#if household}<li>{t('categories.usage.otherRules')}</li>{/if}
									{#if usage.capped}<li>{t('categories.usage.capped')}</li>{/if}
								</ul>
							{/if}
							<div class="flex gap-2">
								<Button
									size="sm"
									variant="destructive"
									disabled={busy || !usage}
									onclick={() => remove(o)}
								>
									{t('categories.delete')}
								</Button>
								<Button size="sm" variant="ghost" onclick={() => (action = null)}>
									{t('common.cancel')}
								</Button>
							</div>
						</div>
					{:else}
						{@render editor(o)}
					{/if}
				{/if}
			</div>
		{/each}
	</Card.Root>
{:else if !error}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('common.loading')}</p>
{/if}
