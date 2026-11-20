<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { decimalSeparator, formatMoney } from '#lib/i18n/format.js';
	import { t, type Key } from '#lib/i18n/index.svelte.js';
	import {
		amountPlaceholder,
		amountText,
		knownCurrency,
		minorOf,
		parseAmount,
		toMoney
	} from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';
	import { roomPercent } from '#lib/portfolio/format.js';
	import type { components } from '#lib/api/schema.js';

	type RoomStatus = components['schemas']['RoomStatus'];

	/** One Account kind's Contribution room for a year: the limit is typed in, the rest is computed. */
	let {
		status,
		defaultCurrency,
		onsaved
	}: { status: RoomStatus; defaultCurrency: string; onsaved: (s: RoomStatus) => void } = $props();

	const decimal = decimalSeparator();
	const limitMinor = $derived(status.limit ? minorOf(status.limit) : null);
	const usedMinor = $derived(status.used ? minorOf(status.used) : 0n);
	const currency = $derived(status.limit?.currency ?? status.used?.currency ?? defaultCurrency);
	// svelte-ignore state_referenced_locally
	let limitText = $state(
		status.limit ? amountText(minorOf(status.limit), status.limit.currency, decimal) : ''
	);
	// svelte-ignore state_referenced_locally
	let currencyText = $state(currency);
	let error = $state('');
	let busy = $state(false);
	const money = (minor: bigint, c = currency) => formatMoney(minor, c);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		const c = currencyText.trim().toUpperCase();
		const minor = knownCurrency(c) ? parseAmount(limitText, c, decimal) : null;
		if (minor === null || minor < 0n) {
			error = t('room.error.limit');
			return;
		}
		busy = true;
		const res = await request(
			api.PUT('/contribution-room/{subtype}/{year}', {
				params: { path: { subtype: status.subtype, year: status.year } },
				body: { limit: toMoney(minor, c) }
			})
		);
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(t('room.saved'));
		onsaved(res.data);
	}
</script>

<Card.Root class="gap-4 rounded-2xl border-none p-5 shadow-sm">
	<div class="flex flex-wrap items-center gap-2">
		<h2 class="text-lg font-semibold">{t(`room.subtype.${status.subtype}` as Key)}</h2>
		<Badge variant={status.status === 'over' ? 'destructive' : 'secondary'}>
			{t(`room.status.${status.status}` as Key)}
		</Badge>
	</div>
	{#if status.status === 'over'}
		<Alert.Root variant="destructive">
			<Alert.Title>{t('room.status.over')}</Alert.Title>
			<Alert.Description>{t('room.overWarning')}</Alert.Description>
		</Alert.Root>
	{/if}
	{#if status.limit}
		<dl class="grid grid-cols-3 gap-3 text-sm">
			<div>
				<dt class="text-muted-foreground">{t('room.limit')}</dt>
				<dd class="tabular-nums">{money(limitMinor ?? 0n)}</dd>
			</div>
			<div>
				<dt class="text-muted-foreground">{t('room.used')}</dt>
				<dd class="tabular-nums">{money(usedMinor)}</dd>
			</div>
			<div>
				<dt class="text-muted-foreground">
					{status.remaining && minorOf(status.remaining) < 0n ? t('room.over') : t('room.left')}
				</dt>
				<dd class="tabular-nums {status.status === 'over' ? 'text-destructive' : ''}">
					{status.remaining
						? money(
								minorOf(status.remaining) < 0n
									? -minorOf(status.remaining)
									: minorOf(status.remaining)
							)
						: ''}
				</dd>
			</div>
		</dl>
		<div
			class="h-2 overflow-hidden rounded-full bg-muted"
			role="progressbar"
			aria-valuemin="0"
			aria-valuemax="100"
			aria-valuenow={roomPercent(usedMinor, limitMinor)}
			aria-label={t(`room.subtype.${status.subtype}` as Key)}
		>
			<div
				class="h-full {status.status === 'over' ? 'bg-destructive' : 'bg-primary'}"
				style:width="{roomPercent(usedMinor, limitMinor)}%"
			></div>
		</div>
	{:else}
		<p class="text-sm text-muted-foreground">
			{t('room.status.unset')}{status.used
				? ` · ${t('room.usedAmount', { amount: money(usedMinor) })}`
				: ''}
		</p>
	{/if}
	{#if status.unconverted > 0}
		<p class="text-sm text-muted-foreground">
			{t('room.unconverted', { count: status.unconverted })}
		</p>
	{/if}
	<form class="flex flex-wrap items-end gap-3" onsubmit={save}>
		<div class="grid gap-1">
			<Label for={`room-${status.subtype}`}>{t('room.limit')}</Label>
			<Input
				id={`room-${status.subtype}`}
				inputmode="decimal"
				required
				placeholder={amountPlaceholder(currency, decimalSeparator())}
				bind:value={limitText}
			/>
		</div>
		<div class="grid w-32 gap-1">
			<Label for={`room-cur-${status.subtype}`}>{t('room.currency')}</Label>
			<Input
				id={`room-cur-${status.subtype}`}
				maxlength={3}
				class="uppercase"
				bind:value={currencyText}
			/>
		</div>
		<Button type="submit" disabled={busy}>{t('room.save')}</Button>
	</form>
	<FormError message={error} />
</Card.Root>
