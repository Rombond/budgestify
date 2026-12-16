// Purchases the bank announced and has not posted yet: shown beside the figures, never in them.
import { api } from '#lib/api/client.js';
import type { components } from '#lib/api/schema.js';
import { minorOf, type Money } from './money.js';
import { request } from './request.js';

export type PendingLine = components['schemas']['PendingLine'];

/** The pending lines of a view, none when they cannot be read. */
export async function loadPending(
	query: { householdId?: string; accountId?: string } = {}
): Promise<PendingLine[]> {
	const res = await request(api.GET('/pending-transactions', { params: { query } }));
	return res.ok ? res.data : [];
}

/** What the pending purchases of a currency add up to, as a positive amount (money coming in is left out). */
export function pendingSpending(lines: PendingLine[], currency: string): Money {
	const minor = lines
		.filter((l) => l.amount.currency === currency && minorOf(l.amount) < 0n)
		.reduce((s, l) => s - minorOf(l.amount), 0n);
	return { minor: minor.toString(), currency };
}
