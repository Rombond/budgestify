<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { t, type Key } from '#lib/i18n/index.svelte.js';
	import { SELECT_CLASS } from '#lib/ledger/data.js';
	import { knownCurrency } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import type { Security } from '#lib/portfolio/operation.js';

	/**
	 * Picks a Security of the User's or their Households' (search by symbol or name) or adds one. `known` collects every
	 * Security seen, so the screen can name them later.
	 */
	let {
		value = $bindable(''),
		known,
		onfound
	}: {
		value: string;
		known: Map<string, Security>;
		onfound: (securities: Security[]) => void;
	} = $props();

	const KINDS = ['stock', 'etf', 'fund', 'crypto', 'cash'] as const;

	let query = $state('');
	let results = $state<Security[]>([]);
	let error = $state('');
	let adding = $state(false);
	let busy = $state(false);
	let draft = $state({ symbol: '', name: '', currency: '', kind: 'stock' as Security['kind'] });

	// search as the User types (after a short pause), and once when the picker opens
	$effect(() => {
		const q = query.trim();
		let stale = false;
		const timer = setTimeout(
			async () => {
				const res = await request(api.GET('/securities', { params: { query: q ? { q } : {} } }));
				if (stale) return;
				if (res.ok) {
					results = res.data;
					onfound(res.data);
					error = '';
				} else error = res.message;
			},
			q ? 250 : 0
		);
		return () => {
			stale = true;
			clearTimeout(timer);
		};
	});

	// the picked one stays listed even when the search no longer matches it
	const options = $derived(
		value && !results.some((s) => s.id === value) && known.has(value)
			? [known.get(value)!, ...results]
			: results
	);

	/** Enter in the search box must not submit the Operation form around the picker. */
	function noSubmit(e: KeyboardEvent) {
		if (e.key === 'Enter') e.preventDefault();
	}

	/** Enter in a field of the new Security creates it, and only it. */
	function createOnEnter(e: KeyboardEvent) {
		if (e.key !== 'Enter' || !(e.target instanceof HTMLInputElement)) return;
		e.preventDefault();
		if (!busy) void create();
	}

	async function create() {
		error = '';
		const currency = draft.currency.trim().toUpperCase();
		if (!draft.symbol.trim() || !draft.name.trim()) {
			error = t('invest.error.symbol');
			return;
		}
		if (!knownCurrency(currency)) {
			error = t('invest.error.securityCurrency');
			return;
		}
		busy = true;
		const res = await request(
			api.POST('/securities', {
				body: { symbol: draft.symbol.trim(), name: draft.name.trim(), currency, kind: draft.kind }
			})
		);
		busy = false;
		if (!res.ok) {
			error =
				res.status === 409
					? t('invest.error.securityExists')
					: res.status === 429
						? t('invest.error.securityRate')
						: res.message;
			return;
		}
		toast.success(t('invest.security.created'));
		onfound([res.data]);
		results = [res.data, ...results.filter((s) => s.id !== res.data.id)];
		value = res.data.id;
		adding = false;
		draft = { symbol: '', name: '', currency: '', kind: 'stock' };
	}
</script>

<div class="grid gap-2">
	<FormError message={error} />
	<Input
		maxlength={100}
		onkeydown={noSubmit}
		placeholder={t('invest.security.search')}
		aria-label={t('invest.security.search')}
		bind:value={query}
	/>
	<select id="op-security" class={SELECT_CLASS} aria-label={t('invest.field.security')} bind:value>
		<option value="" disabled>{t('invest.field.pickSecurity')}</option>
		{#each options as s (s.id)}
			<option value={s.id}>
				{s.symbol} · {s.name} ({s.currency}, {t(`invest.security.kind.${s.kind}` as Key)})
			</option>
		{/each}
	</select>
	{#if results.length === 0 && query.trim()}
		<p class="text-sm text-muted-foreground">{t('invest.security.none')}</p>
	{/if}
	{#if !adding}
		<Button
			type="button"
			variant="ghost"
			size="sm"
			class="justify-self-start"
			onclick={() => (adding = true)}
		>
			{t('invest.security.new')}
		</Button>
	{:else}
		<div class="grid gap-3 rounded-lg border p-3">
			<div class="grid gap-3 sm:grid-cols-2" role="presentation" onkeydown={createOnEnter}>
				<div class="grid gap-2">
					<Label for="sec-symbol">{t('invest.security.symbol')}</Label>
					<Input id="sec-symbol" maxlength={32} class="uppercase" bind:value={draft.symbol} />
				</div>
				<div class="grid gap-2">
					<Label for="sec-name">{t('invest.security.name')}</Label>
					<Input id="sec-name" maxlength={200} bind:value={draft.name} />
				</div>
				<div class="grid gap-2">
					<Label for="sec-currency">{t('invest.security.currency')}</Label>
					<Input id="sec-currency" maxlength={3} class="uppercase" bind:value={draft.currency} />
				</div>
				<div class="grid gap-2">
					<Label for="sec-kind">{t('invest.security.kind')}</Label>
					<select id="sec-kind" class={SELECT_CLASS} bind:value={draft.kind}>
						{#each KINDS as k (k)}
							<option value={k}>{t(`invest.security.kind.${k}` as Key)}</option>
						{/each}
					</select>
				</div>
			</div>
			<div class="flex gap-2">
				<!-- not a nested form: the Operation form around this picker is submitted by its own button -->
				<Button type="button" size="sm" disabled={busy} onclick={create}>
					{t('invest.security.create')}
				</Button>
				<Button type="button" variant="ghost" size="sm" onclick={() => (adding = false)}>
					{t('common.cancel')}
				</Button>
			</div>
		</div>
	{/if}
</div>
