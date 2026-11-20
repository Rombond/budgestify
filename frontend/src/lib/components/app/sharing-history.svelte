<script lang="ts">
	import { resolve } from '$app/paths';
	import { splitRuleText } from '#lib/components/app/split-rule-text.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { decimalSeparator, formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { describe, type AuditEntry } from '#lib/sharing/history.js';

	/** names: Members and Guests by id (the actors and the people the entries name). */
	let { entries, names }: { entries: AuditEntry[]; names: Map<string, string> } = $props();

	const decimal = decimalSeparator();
	const nameOf = (id: string | undefined | null) => (id && names.get(id)) || t('split.former');
</script>

{#if entries.length === 0}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('history.empty')}</p>
{:else}
	<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
		{#each entries as e (e.id)}
			{@const d = describe(e)}
			<div class="flex flex-col gap-1 px-5 py-3 text-sm">
				<span class="text-muted-foreground">
					{t('history.by', {
						name: nameOf(e.actorId),
						date: formatDate(e.at, { dateStyle: 'medium', timeStyle: 'short' })
					})}
				</span>
				<span class="break-words">
					{#if d.subject === 'default_rule'}
						{t('sharing.history.defaultRule', {
							date: d.effectiveFrom ? formatDate(`${d.effectiveFrom}T00:00:00`) : '',
							rule: d.rule ? splitRuleText(d.rule, nameOf, decimal) : '—'
						})}
					{:else if d.subject === 'transaction'}
						<a
							class="text-primary underline-offset-4 hover:underline"
							href={resolve('/(app)/transactions/[transactionId]', {
								transactionId: d.transactionId
							})}
						>
							{t('sharing.history.line')}
						</a>
						{#if d.cleared}
							{t('sharing.history.cleared')}
						{:else}
							{d.rule ? splitRuleText(d.rule, nameOf, decimal) : t('split.followsDefault')}
							{#if d.paidByMemberId}
								· {t('sharing.history.paidBy', { name: nameOf(d.paidByMemberId) })}
							{/if}
						{/if}
					{:else if d.subject === 'settlement'}
						{t(
							d.status === 'confirmed'
								? 'sharing.history.settlement.confirmed'
								: d.status === 'cancelled'
									? 'sharing.history.settlement.cancelled'
									: 'sharing.history.settlement.paid',
							{
								from: nameOf(d.from),
								to: nameOf(d.to),
								amount: d.amount ? formatMoney(BigInt(d.amount.minor), d.amount.currency) : ''
							}
						)}
					{:else}
						{t('sharing.history.hidden')}
					{/if}
				</span>
			</div>
		{/each}
	</Card.Root>
{/if}
