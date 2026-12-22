// Loaders of the sharing screens (ADR 0013).
import { api } from '#lib/api/client.js';
import type { components } from '#lib/api/schema.js';
import { loadMembers, type Member } from '#lib/ledger/data.js';
import { request, type Result } from '#lib/ledger/request.js';
import type { Participant } from './split.js';
import type { Party } from './settlements.js';

export type Guest = components['schemas']['Guest'];
export type MemberBalance = components['schemas']['MemberBalance'];

export function loadGuests(householdId: string): Promise<Result<Guest[]>> {
	return request(
		api.GET('/households/{householdId}/guests', { params: { path: { householdId } } })
	);
}

export function loadSettlements(
	householdId: string
): Promise<Result<components['schemas']['Settlement'][]>> {
	return request(
		api.GET('/households/{householdId}/settlements', { params: { path: { householdId } } })
	);
}

/** Who can share a line of a Household: its Members, and a trip's Guests. */
export async function loadParticipants(
	householdId: string,
	trip: boolean
): Promise<Result<Participant[]>> {
	const [members, guests] = await Promise.all([
		loadMembers(householdId),
		trip ? loadGuests(householdId) : Promise.resolve<Result<Guest[]>>({ ok: true, data: [] })
	]);
	if (!members.ok) return members;
	if (!guests.ok) return guests;
	return {
		ok: true,
		data: [
			...members.data.map((m) => ({ id: m.userId, name: m.displayName, guest: false })),
			...guests.data.map((g) => ({ id: g.id, name: g.name, guest: true }))
		]
	};
}

/** Everyone the balances and Settlements can name: Members, Guests, and former ones while they still appear. */
export function partyMap(
	members: Member[],
	guests: Guest[],
	balances: MemberBalance[]
): Map<string, Party> {
	const map = new Map<string, Party>();
	for (const m of members)
		map.set(m.userId, { id: m.userId, name: m.displayName, guest: false, former: false });
	for (const g of guests) map.set(g.id, { id: g.id, name: g.name, guest: true, former: false });
	for (const b of balances)
		map.set(b.memberId, { id: b.memberId, name: b.name, guest: b.guest, former: b.former });
	return map;
}
