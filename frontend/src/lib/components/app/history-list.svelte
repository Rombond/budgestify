<script lang="ts">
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
		'archived'
	] as const;
	type Field = (typeof FIELDS)[number];
	const MONEY = new Set<Field>(['amount', 'openingBalance']);

	function show(e: AuditEntry, snapshot: Record<string, unknown>, field: Field): string {
		if (field === 'owner') {
			// a line is owned by a Member, or by the Household (Shared); Accounts are not shown this way
			if (e.entityType !== 'transaction' || !('accountId' in snapshot)) return '';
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
		if (field === 'date') return formatDate(`${String(v)}T00:00:00`);
		if (field === 'tags') return Array.isArray(v) ? v.join(', ') : '';
		if (typeof v === 'boolean') return v ? t('history.yes') : t('history.no');
		if (field.endsWith('Id')) return names.get(String(v)) ?? t('history.unknown');
		return String(v);
	}

	function changes(e: AuditEntry): { field: Field; before: string; after: string }[] {
		const before = (e.before ?? {}) as Record<string, unknown>;
		const after = (e.after ?? {}) as Record<string, unknown>;
		return FIELDS.map((field) => ({
			field,
			before: show(e, before, field),
			after: show(e, after, field)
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
							name: (e.actorId && names.get(e.actorId)) || t('history.unknown'),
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
								{c.after || '—'}
							</dd>
						{/each}
					</dl>
				{/if}
			</div>
		{/each}
	</Card.Root>
{/if}
