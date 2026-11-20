<script lang="ts">
	import { resolve } from '$app/paths';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { formatDate, formatMoney } from '#lib/i18n/format.js';
	import { t, type Key } from '#lib/i18n/index.svelte.js';
	import type { AuditEntry } from '#lib/ledger/data.js';

	/** names: Users, Accounts, Households and categories by id, for the ids in the snapshots. */
	let { entries, names }: { entries: AuditEntry[]; names: Map<string, string> } = $props();

	// the fields shown from the versioned snapshots ("v": 1), in this order; `owner` is derived
	const FIELDS = [
		'name',
		'accountId',
		'amount',
		'openingBalance',
		'date',
		'description',
		'categoryId',
		'householdId',
		'owner',
		'personalChargeUserId',
		'tags',
		'note',
		'every',
		'unit',
		'dayMode',
		'start',
		'end',
		'count',
		'graceDays',
		'transactionId',
		'skipped',
		'archived',
		'source'
	] as const;
	type Field = (typeof FIELDS)[number];
	const MONEY = new Set<Field>(['amount', 'openingBalance']);

	function show(e: AuditEntry, snapshot: Record<string, unknown>, field: Field): string {
		if (field === 'owner') {
			// a line is owned by a Member, or by the Household (Shared); Accounts are not shown this way
			// (a Recurring charge's own snapshot has a name; its Due items' have none)
			const line = e.entityType === 'transaction' && 'accountId' in snapshot;
			const charge = e.entityType === 'recurring_charge' && 'name' in snapshot;
			if (!line && !charge) return '';
			const owner = snapshot.ownerUserId;
			if (owner) return names.get(String(owner)) ?? t('history.unknown');
			return snapshot.householdId ? t('tx.shared') : '';
		}
		const v = snapshot[field];
		if (v === undefined || v === null || v === '') return '';
		if (MONEY.has(field) && typeof v === 'object' && 'minor' in v && 'currency' in v) {
			try {
				return formatMoney(BigInt(String(v.minor)), String(v.currency));
			} catch {
				return '';
			}
		}
		if (field === 'unit')
			return t(`recurring.unit.${String(v)}` as Key, {
				every: Number(snapshot.every) || 1
			});
		if (field === 'dayMode') return t(`recurring.dayMode.${String(v)}` as Key);
		if (field === 'source') return t(`history.source.${String(v)}` as Key);
		if (field === 'transactionId') return String(v);
		if (field === 'date' || field === 'start' || field === 'end')
			return formatDate(`${String(v)}T00:00:00`);
		if (field === 'tags') return Array.isArray(v) ? v.join(', ') : '';
		if (typeof v === 'boolean') return v ? t('history.yes') : t('history.no');
		if (field.endsWith('Id')) return names.get(String(v)) ?? t('history.unknown');
		return String(v);
	}

	// a match, unmatch, skip or unskip of a Due item: its date and its Transaction only
	const DUE_ACTIONS = new Set(['match', 'unmatch', 'skip', 'unskip']);

	type Change = { field: Field; before: string; after: string; link?: string };

	function changes(e: AuditEntry): Change[] {
		const before = (e.before ?? {}) as Record<string, unknown>;
		const after = (e.after ?? {}) as Record<string, unknown>;
		if (DUE_ACTIONS.has(e.action)) {
			const out: Change[] = [
				{ field: 'date', before: '', after: show(e, { ...before, ...after }, 'date') }
			];
			const id = String(after.transactionId || before.transactionId || '');
			if (id) {
				const settled = e.action === 'match';
				out.push({
					field: 'transactionId',
					before: settled ? '' : id,
					after: settled ? id : '',
					link: id
				});
			}
			return out.filter((c) => c.before || c.after);
		}
		return FIELDS.map((field) => ({
			field,
			before: show(e, before, field),
			after: show(e, after, field),
			link:
				field === 'transactionId' && after.transactionId ? String(after.transactionId) : undefined
		})).filter(
			(c) =>
				c.before !== c.after &&
				// a creation lists what was set, not the defaults (false flags)
				!(e.action === 'create' && c.after === t('history.no'))
		);
	}
</script>

{#if entries.length === 0}
	<p class="text-sm text-muted-foreground" aria-live="polite">{t('history.empty')}</p>
{:else}
	<Card.Root class="gap-0 divide-y overflow-hidden rounded-2xl border-none py-0 shadow-sm">
		{#each entries as e (e.id)}
			<div class="flex flex-col gap-2 px-5 py-3 text-sm">
				<div class="flex flex-wrap items-center gap-2">
					<Badge variant={e.action === 'delete' ? 'destructive' : 'secondary'}>
						{t(`history.action.${e.action}`)}
					</Badge>
					<span class="text-muted-foreground">
						{t('history.by', {
							name:
								e.actorId === 'system:connector'
									? t('history.connector')
									: (e.actorId && names.get(e.actorId)) || t('history.unknown'),
							date: formatDate(e.at, { dateStyle: 'medium', timeStyle: 'short' })
						})}
					</span>
				</div>
				{#if e.action !== 'delete'}
					<dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
						{#each changes(e) as c (c.field)}
							<dt class="text-muted-foreground">{t(`history.field.${c.field}` as Key)}</dt>
							<dd class="min-w-0 break-words">
								{#if c.before}
									<span class="sr-only">{t('history.before')}</span>
									<s class="text-muted-foreground">{c.before}</s>
									<span aria-hidden="true">→</span>
									<span class="sr-only">{t('history.after')}</span>
								{/if}
								{#if c.link && c.after}
									<a
										class="text-primary underline-offset-4 hover:underline"
										href={resolve('/(app)/transactions/[transactionId]', { transactionId: c.link })}
									>
										{c.after}
									</a>
								{:else}
									{c.after || '—'}
								{/if}
							</dd>
						{/each}
					</dl>
				{/if}
			</div>
		{/each}
	</Card.Root>
{/if}
