import { expect, it } from 'vitest';
import { pendingSpending } from './pending.js';

it('adds up the purchases of one currency', () => {
	const line = (minor: string, currency: string) => ({
		id: minor,
		accountId: 'a',
		description: '',
		date: '2026-11-18',
		amount: { minor, currency }
	});
	const lines = [line('-8420', 'CAD'), line('-100', 'CAD'), line('500', 'CAD'), line('-9', 'USD')];
	expect(pendingSpending(lines, 'CAD')).toEqual({ minor: '8520', currency: 'CAD' });
	expect(pendingSpending([], 'CAD').minor).toBe('0');
});
