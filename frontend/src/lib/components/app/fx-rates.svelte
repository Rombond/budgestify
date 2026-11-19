<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import type { components } from '#lib/api/schema.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { formatDate } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { request } from '#lib/ledger/request.js';

	type FxRate = components['schemas']['FxRate'];

	let {
		householdId,
		householdName,
		referenceCurrency,
		isAdmin
	}: {
		householdId: string;
		householdName: string;
		referenceCurrency: string;
		isAdmin: boolean;
	} = $props();

	let rates = $state<FxRate[] | null>(null);
	let error = $state('');
	/** The rate typed per currency. */
	let typed = $state<Record<string, string>>({});
	let busy = $state<string[]>([]);

	async function load(id: string) {
		const res = await request(
			api.GET('/households/{householdId}/fx-rates', { params: { path: { householdId: id } } })
		);
		return res;
	}

	$effect(() => {
		const id = householdId;
		rates = null;
		error = '';
		let stale = false;
		void load(id).then((res) => {
			if (stale) return;
			if (res.ok) rates = res.data;
			else error = res.message;
		});
		return () => {
			stale = true;
		};
	});

	/** Days since the automatic rate behind a line; stale past a long weekend (4 days). */
	const STALE_DAYS = 4;
	function age(r: FxRate): number {
		if (r.forced || !r.date) return 0;
		return Math.floor((Date.now() - new Date(r.date + 'T00:00:00Z').getTime()) / 86_400_000);
	}

	let other = $state({ currency: '', rate: '' });

	async function forceOther(e: SubmitEvent) {
		const currency = other.currency.trim().toUpperCase();
		if (!/^[A-Z]{3}$/.test(currency)) {
			e.preventDefault();
			error = t('fx.error.currency');
			return;
		}
		typed[currency] = other.rate;
		await force(e, currency);
		if (!error) other = { currency: '', rate: '' };
	}

	function source(r: FxRate): string {
		if (!r.source) return t('fx.none', { currency: r.currency });
		return t(`fx.source.${r.source}`, { date: r.date ? formatDate(r.date) : '' });
	}

	async function reload() {
		const res = await load(householdId);
		if (res.ok) rates = res.data;
		else error = res.message;
	}

	async function force(e: SubmitEvent, currency: string) {
		e.preventDefault();
		error = '';
		const rate = (typed[currency] ?? '').trim();
		if (!/^[0-9]+(\.[0-9]+)?$/.test(rate) || Number(rate) <= 0) {
			error = t('fx.error.rate');
			return;
		}
		busy = [...busy, currency];
		const res = await request(
			api.PUT('/households/{householdId}/fx-rates/{currency}', {
				params: { path: { householdId, currency } },
				body: { rate }
			})
		);
		busy = busy.filter((c) => c !== currency);
		if (!res.ok) {
			error = res.message;
			return;
		}
		typed[currency] = '';
		toast.success(t('fx.saved'));
		await reload();
	}

	async function clear(currency: string) {
		error = '';
		busy = [...busy, currency];
		const res = await request(
			api.DELETE('/households/{householdId}/fx-rates/{currency}', {
				params: { path: { householdId, currency } }
			})
		);
		busy = busy.filter((c) => c !== currency);
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('fx.cleared'));
		await reload();
	}
</script>

<section class="space-y-2">
	<h2 class="px-1 text-sm font-medium text-muted-foreground">{t('fx.title')}</h2>
	<p class="px-1 text-sm text-muted-foreground">
		{t('fx.description', { currency: referenceCurrency, household: householdName })}
	</p>
	<FormError message={error} />
	{#if rates === null}
		{#if !error}<p class="px-1 text-sm text-muted-foreground" aria-live="polite">
				{t('common.loading')}
			</p>{/if}
	{:else if rates.length === 0}
		<p class="px-1 text-sm text-muted-foreground">{t('fx.empty')}</p>
	{:else}
		<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
			{#each rates as r (r.currency)}
				<div class="flex flex-col gap-3 px-5 py-4">
					<div class="flex flex-wrap items-center gap-3">
						<div class="flex min-w-0 flex-1 flex-col gap-0.5">
							<span class="font-medium tabular-nums">
								{#if r.rate}
									{t('fx.rate', { currency: r.currency, rate: r.rate, reference: r.reference })}
								{:else}
									{r.currency}
								{/if}
							</span>
							<span class="text-sm text-muted-foreground">{source(r)}</span>
							{#if age(r) > STALE_DAYS}
								<span class="text-sm text-destructive">{t('fx.stale', { days: age(r) })}</span>
							{/if}
						</div>
						{#if r.forced}<Badge variant="secondary">{t('fx.source.manual')}</Badge>{/if}
						{#if isAdmin && r.forced}
							<Button
								size="sm"
								variant="ghost"
								disabled={busy.includes(r.currency)}
								onclick={() => clear(r.currency)}
							>
								{t('fx.clear')}
							</Button>
						{/if}
					</div>
					{#if isAdmin}
						<form class="flex items-end gap-2" onsubmit={(e) => force(e, r.currency)}>
							<div class="grid flex-1 gap-1">
								<Label for={`fx-${r.currency}`} class="sr-only">
									{t('fx.field.rate', { currency: r.currency })}
								</Label>
								<Input
									id={`fx-${r.currency}`}
									inputmode="decimal"
									maxlength={30}
									autocomplete="off"
									placeholder={t('fx.field.rate', { currency: r.currency })}
									bind:value={typed[r.currency]}
								/>
							</div>
							<Button type="submit" size="sm" disabled={busy.includes(r.currency)}>
								{t('fx.save')}
							</Button>
						</form>
					{/if}
				</div>
			{/each}
		</Card.Root>
	{/if}
	{#if isAdmin}
		<Card.Root class="rounded-2xl border-none shadow-sm">
			<Card.Header><Card.Title>{t('fx.other.title')}</Card.Title></Card.Header>
			<Card.Content>
				<form class="flex flex-wrap items-end gap-2" onsubmit={forceOther}>
					<div class="grid flex-1 gap-1">
						<Label for="fx-other-currency" class="sr-only">{t('fx.field.currency')}</Label>
						<Input
							id="fx-other-currency"
							maxlength={3}
							class="uppercase"
							autocomplete="off"
							placeholder={t('fx.field.currency')}
							bind:value={other.currency}
						/>
					</div>
					<div class="grid flex-1 gap-1">
						<Label for="fx-other-rate" class="sr-only">
							{t('fx.field.rate', { currency: '' })}
						</Label>
						<Input
							id="fx-other-rate"
							inputmode="decimal"
							maxlength={30}
							autocomplete="off"
							placeholder={t('fx.save')}
							bind:value={other.rate}
						/>
					</div>
					<Button type="submit" size="sm">{t('fx.save')}</Button>
				</form>
			</Card.Content>
		</Card.Root>
	{/if}
</section>
