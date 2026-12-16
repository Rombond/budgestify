<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api/client.js';
	import FormError from '#lib/components/app/form-error.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { inputOfCharge, type RecurringCharge } from '#lib/ledger/recurring.js';
	import { request } from '#lib/ledger/request.js';

	/** A bill that changed price: say it, and update the plan or ignore it. */
	let { charge, onchanged }: { charge: RecurringCharge; onchanged: () => void } = $props();

	const change = $derived(charge.priceChange);
	const money = (m: Money) => formatMoney(minorOf(m), m.currency);
	let error = $state('');
	let busy = $state(false);

	async function run(call: ReturnType<typeof update> | ReturnType<typeof ignore>, done: string) {
		busy = true;
		error = '';
		const res = await call;
		busy = false;
		if (!res.ok) {
			error = res.message;
			return;
		}
		toast.success(done);
		onchanged();
	}
	const path = $derived({ params: { path: { chargeId: charge.id } } });
	const update = () =>
		request(
			api.PUT('/recurring-charges/{chargeId}', {
				...path,
				body: {
					...inputOfCharge(charge, charge.archived),
					amount: change!.amount,
					amountFrom: change!.since
				}
			})
		);
	const ignore = () => request(api.DELETE('/recurring-charges/{chargeId}/price-change', path));
</script>

{#if change}
	{@const yearly = minorOf(change.yearly)}
	<div class="flex flex-col gap-3 rounded-2xl bg-destructive/10 px-5 py-4 text-sm" role="status">
		<p>
			<span class="font-medium">
				{t('recurring.price.changed', {
					now: money(change.amount),
					before: money(charge.amount),
					date: formatDate(`${change.since}T00:00:00`)
				})}
			</span>
			{t(yearly < 0n ? 'recurring.price.more' : 'recurring.price.less', {
				amount: formatMoney(yearly < 0n ? -yearly : yearly, change.yearly.currency)
			})}
		</p>
		<FormError message={error} />
		<div class="flex gap-2">
			<Button size="sm" disabled={busy} onclick={() => run(update(), t('recurring.saved'))}>
				{t('recurring.price.update')}
			</Button>
			<Button
				size="sm"
				variant="outline"
				disabled={busy}
				onclick={() => run(ignore(), t('recurring.price.ignored'))}
			>
				{t('recurring.price.ignore')}
			</Button>
		</div>
	</div>
{/if}
