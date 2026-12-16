<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { loadAccounts, type Account } from '#lib/ledger/data.js';
	import { minorOf, type Money } from '#lib/ledger/money.js';
	import { request } from '#lib/ledger/request.js';

	/** The Accounts of the view that what is planned would take below zero, and when. Nothing when all hold. */
	let { householdId }: { householdId?: string } = $props();

	let short = $state<{ account: Account; balance: Money; date: string }[]>([]);

	$effect(() => {
		const hh = householdId;
		let stale = false;
		short = [];
		void (async () => {
			const all = await loadAccounts();
			if (!all.ok || stale) return;
			const held = all.data.filter(
				(a) =>
					(a.type === 'checking' || a.type === 'savings') &&
					!a.archived &&
					!a.hidden &&
					(a.householdId ?? undefined) === hh &&
					minorOf(a.balance) >= 0n
			);
			const found = await Promise.all(
				held.map(async (account) => {
					const res = await request(
						api.GET('/accounts/{accountId}/projection', {
							params: { path: { accountId: account.id } }
						})
					);
					return res.ok && minorOf(res.data.lowest.balance) < 0n
						? [{ account, ...res.data.lowest }]
						: [];
				})
			);
			if (!stale) short = found.flat();
		})();
		return () => {
			stale = true;
		};
	});
</script>

{#each short as s (s.account.id)}
	<p class="rounded-2xl bg-destructive/10 px-5 py-4 text-sm" role="status">
		<a
			class="font-medium underline-offset-4 hover:underline"
			href={resolve('/(app)/accounts/[accountId]', { accountId: s.account.id })}
		>
			{t('projection.short', {
				account: s.account.name,
				amount: formatMoney(minorOf(s.balance), s.balance.currency),
				date: formatDate(`${s.date}T00:00:00`)
			})}
		</a>
	</p>
{/each}
