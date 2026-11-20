import { describe, expect, it } from 'vitest';
import {
	describe as describeEntry,
	ruleVersions,
	versionStatus,
	type AuditEntry
} from './history.js';

const entry = (
	over: Partial<Omit<AuditEntry, 'before' | 'after'>> & { before?: unknown; after?: unknown }
) =>
	({
		id: 'e',
		entityType: 'household_sharing',
		entityId: 'h',
		action: 'update',
		at: '2026-11-10T10:00:00Z',
		...over
	}) as AuditEntry;

describe('describe', () => {
	it('reads a default rule change', () => {
		const d = describeEntry(
			entry({
				after: {
					v: 1,
					subject: 'default_rule',
					effectiveFrom: '2026-11-01',
					rule: { v: 1, kind: 'equal' }
				}
			})
		);
		expect(d).toEqual({
			subject: 'default_rule',
			effectiveFrom: '2026-11-01',
			rule: { kind: 'equal' }
		});
	});
	it('reads a cleared override from a delete', () => {
		const d = describeEntry(
			entry({
				action: 'delete',
				before: { v: 1, subject: 'transaction', transactionId: 't', paidByMemberId: 'zoe' }
			})
		);
		expect(d).toMatchObject({ subject: 'transaction', cleared: true, paidByMemberId: 'zoe' });
	});
	it('reads a Settlement event with its previous status', () => {
		const snap = (status: string) => ({
			v: 1,
			subject: 'settlement',
			settlementId: 's',
			from: 'a',
			to: 'b',
			amount: { minor: 100, currency: 'EUR' },
			status
		});
		expect(describeEntry(entry({ before: snap('paid'), after: snap('confirmed') }))).toMatchObject({
			subject: 'settlement',
			status: 'confirmed',
			previous: 'paid',
			amount: { minor: '100', currency: 'EUR' }
		});
	});
	it('copes with hidden or unknown snapshots', () => {
		expect(describeEntry(entry({}))).toEqual({ subject: 'unknown' });
		expect(describeEntry(entry({ after: { v: 1, subject: 'other' } }))).toEqual({
			subject: 'unknown'
		});
	});
});

describe('ruleVersions', () => {
	const change = (id: string, from: string, at: string, kind = 'equal') =>
		entry({
			id,
			at,
			after: { v: 1, subject: 'default_rule', effectiveFrom: from, rule: { v: 1, kind } }
		});
	it('lists one version per start date, the latest change of that date, newest date first', () => {
		const versions = ruleVersions([
			change('1', '2026-10-01', '2026-10-01T00:00:00Z'),
			entry({ id: 'x', after: { v: 1, subject: 'settlement', status: 'paid' } }),
			change('3', '2026-11-01', '2026-11-02T00:00:00Z'),
			change('2', '2026-11-01', '2026-11-01T00:00:00Z', 'income_proportional')
		]);
		expect(versions.map((v) => v.id)).toEqual(['3', '1']);
	});
	it('marks the version in force and the ones to come', () => {
		const versions = ruleVersions([
			change('1', '2026-10-01', '2026-10-01T00:00:00Z'),
			change('2', '2026-11-01', '2026-10-20T00:00:00Z'),
			change('3', '2026-12-01', '2026-10-21T00:00:00Z')
		]);
		const st = versionStatus(versions, '2026-11-15');
		expect(st.current).toBe('2');
		expect([...st.upcoming]).toEqual(['3']);
		expect(versionStatus(versions, '2026-09-01').current).toBeUndefined();
	});
});
