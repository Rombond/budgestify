import { describe, expect, it } from 'vitest';
import { chargesInScope } from './data.js';
import {
	mostCommonCurrency,
	buildCapTree,
	capProgress,
	categoryNames,
	flattenCapTree,
	statusProgress
} from './caps.js';
import { firstDay, monthFromParams, monthOf, shiftMonth, validMonth } from './month.js';
import {
	deltaFor,
	draftFromScenario,
	draftToInput,
	emptyLine,
	formatDelta,
	goneCharges,
	lineFromCharge,
	signOf,
	type Scenario
} from './scenario.js';

const eur = (minor: string) => ({ minor, currency: 'EUR' });

describe('cap tree', () => {
	const tree = [
		{
			id: 'food',
			name: 'Food',
			nameCustom: true,
			kind: 'expense' as const,
			children: [
				{ id: 'groc', name: 'Groceries', nameCustom: true, kind: 'expense' as const, children: [] }
			]
		},
		{ id: 'pay', name: 'Salary', nameCustom: true, kind: 'income' as const, children: [] }
	];
	const report = {
		caps: [{ categoryId: 'groc', amount: eur('20000'), updatedAt: '2026-01-01T00:00:00Z' }],
		statuses: [
			{
				categoryId: 'groc',
				cap: eur('20000'),
				spent: eur('5000'),
				remaining: eur('15000'),
				over: false
			}
		]
	};

	it('attaches caps and statuses and leaves income out', () => {
		const nodes = buildCapTree(tree, report);
		expect(nodes.map((n) => n.id)).toEqual(['food']);
		const flat = flattenCapTree(nodes);
		expect(flat.map((n) => [n.id, n.depth])).toEqual([
			['food', 0],
			['groc', 1]
		]);
		expect(flat[0].cap).toBeUndefined();
		expect(flat[1].cap?.amount.minor).toBe('20000');
		expect(flat[1].status?.spent.minor).toBe('5000');
	});

	it('names every category', () => {
		expect([...categoryNames(tree).keys()]).toEqual(['food', 'groc', 'pay']);
	});

	it('computes progress', () => {
		expect(capProgress(5000n, 20000n)).toEqual({ percent: 25, over: false });
		expect(capProgress(20000n, 20000n)).toEqual({ percent: 100, over: false });
		expect(capProgress(20001n, 20000n)).toEqual({ percent: 100, over: true });
		expect(capProgress(-10n, 100n)).toEqual({ percent: 0, over: false });
		expect(capProgress(0n, 0n)).toEqual({ percent: 0, over: false });
		expect(capProgress(1n, 0n)).toEqual({ percent: 100, over: true });
		expect(statusProgress({ ...report.statuses[0], over: true }).over).toBe(true);
	});
});

describe('months', () => {
	it('validates and shifts', () => {
		expect(validMonth('2026-11')).toBe(true);
		expect(validMonth('2026-13')).toBe(false);
		expect(validMonth('1899-12')).toBe(false);
		expect(shiftMonth('2026-12', 1)).toBe('2027-01');
		expect(shiftMonth('2026-01', -1)).toBe('2025-12');
		expect(shiftMonth('2026-05', -17)).toBe('2024-12');
		expect(monthOf(new Date(2026, 1, 3))).toBe('2026-02');
		expect(firstDay('2026-02')).toBe('2026-02-01');
	});

	it('reads ?month= with a fallback', () => {
		const now = new Date(2026, 10, 19);
		expect(monthFromParams(new URLSearchParams('month=2025-03'), now)).toBe('2025-03');
		expect(monthFromParams(new URLSearchParams('month=bad'), now)).toBe('2026-11');
		expect(monthFromParams(new URLSearchParams(), now)).toBe('2026-11');
	});
});

describe('scenario draft', () => {
	const schedule = {
		every: 1,
		unit: 'month' as const,
		dayMode: 'fixed' as const,
		start: '2026-01-05'
	};
	const scenario: Scenario = {
		id: 's1',
		name: 'Move',
		removeChargeIds: ['rent'],
		lines: [
			{
				id: 'n1',
				name: 'New rent',
				kind: 'charge',
				amount: eur('90000'),
				schedule: { ...schedule, count: 12 }
			},
			{ id: 'gym', chargeId: 'gym', name: 'Gym', kind: 'charge', amount: eur('2500'), schedule }
		],
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	};

	it('round-trips a saved Scenario', () => {
		const draft = draftFromScenario(scenario);
		expect(draft.lines[0].amount).toBe('900.00');
		expect(draft.lines[0].ends).toBe('count');
		const res = draftToInput(draft);
		expect(res).toEqual({
			ok: true,
			body: {
				name: 'Move',
				removeChargeIds: ['rent'],
				lines: [
					{
						name: 'New rent',
						kind: 'charge',
						amount: eur('90000'),
						schedule: { ...schedule, count: 12 }
					},
					{ chargeId: 'gym', name: 'Gym', kind: 'charge', amount: eur('2500'), schedule }
				]
			}
		});
	});

	it('sends householdId when given and sends a fixed dayMode for days and weeks', () => {
		const line = {
			...emptyLine('EUR', '2026-02-01'),
			name: 'Bonus',
			kind: 'income' as const,
			amount: '1 000,50',
			unit: 'week' as const
		};
		const res = draftToInput(
			{ name: ' Plan ', removeChargeIds: [], lines: [line] },
			{ householdId: 'h1', decimal: ',' }
		);
		expect(res.ok && res.body).toEqual({
			householdId: 'h1',
			name: 'Plan',
			removeChargeIds: [],
			lines: [
				{
					name: 'Bonus',
					kind: 'income',
					amount: eur('100050'),
					schedule: { every: 1, unit: 'week', dayMode: 'fixed', start: '2026-02-01' }
				}
			]
		});
	});

	it('reports the first invalid field', () => {
		const ok = { ...emptyLine('EUR', '2026-02-01'), name: 'x', amount: '1' };
		const bad = (patch: object, removes: string[] = []) =>
			draftToInput({ name: 'n', removeChargeIds: removes, lines: [{ ...ok, ...patch }] });
		expect(draftToInput({ name: ' ', removeChargeIds: [], lines: [] })).toEqual({
			ok: false,
			error: { field: 'name' }
		});
		expect(bad({ amount: '-1' })).toEqual({ ok: false, error: { field: 'amount', line: 0 } });
		expect(bad({ amount: '0' })).toEqual({ ok: false, error: { field: 'amount', line: 0 } });
		expect(bad({ currency: 'XXQ' })).toEqual({ ok: false, error: { field: 'currency', line: 0 } });
		expect(bad({ every: '0' })).toEqual({ ok: false, error: { field: 'every', line: 0 } });
		expect(bad({ start: '2026-02' })).toEqual({ ok: false, error: { field: 'start', line: 0 } });
		expect(bad({ ends: 'end', end: '2026-01-01' })).toEqual({
			ok: false,
			error: { field: 'end', line: 0 }
		});
		expect(bad({ ends: 'count', count: 'x' })).toEqual({
			ok: false,
			error: { field: 'count', line: 0 }
		});
		expect(bad({ name: '' })).toEqual({ ok: false, error: { field: 'lineName', line: 0 } });
		expect(bad({ chargeId: 'c1' }, ['c1'])).toEqual({
			ok: false,
			error: { field: 'duplicate', line: 0 }
		});
	});

	it('fills a replacement line from a charge', () => {
		const l = lineFromCharge({
			id: 'c1',
			name: 'Salary',
			amount: eur('250000'),
			shared: false,
			schedule: {
				every: 1,
				unit: 'month',
				start: '2026-01-28',
				dayMode: 'last_business_day',
				end: '2026-12-31'
			},
			graceDays: 3,
			archived: false,
			createdAt: '',
			updatedAt: ''
		});
		expect(l).toMatchObject({
			chargeId: 'c1',
			kind: 'income',
			amount: '2500.00',
			dayMode: 'last_business_day',
			ends: 'end',
			end: '2026-12-31'
		});
		expect(
			lineFromCharge({
				...scenario.lines[1],
				id: 'c2',
				amount: eur('-1234'),
				shared: false,
				graceDays: 3,
				archived: false,
				createdAt: '',
				updatedAt: ''
			})
		).toMatchObject({ kind: 'charge', amount: '12.34' });
	});
});

describe('deltas', () => {
	const fmt = (m: bigint) => `${m}€`;
	it('formats with an explicit sign', () => {
		expect(formatDelta(150n, fmt)).toBe('+150€');
		expect(formatDelta(-150n, fmt)).toBe('−150€');
		expect(formatDelta(0n, fmt)).toBe('0€');
		expect(signOf(-1n)).toBe('negative');
		expect(signOf(0n)).toBe('zero');
		expect(signOf(2n)).toBe('positive');
	});
	it('finds a currency', () => {
		const t = { currency: 'USD' } as Parameters<typeof deltaFor>[0][number];
		expect(deltaFor([t], 'USD')).toBe(t);
		expect(deltaFor([t], 'EUR')).toBeUndefined();
	});
});

describe('charges in scope', () => {
	const base = {
		amount: eur('-100'),
		schedule: { every: 1, unit: 'month' as const, dayMode: 'fixed' as const, start: '2026-01-01' },
		graceDays: 3,
		archived: false,
		createdAt: '',
		updatedAt: ''
	};
	const charges = [
		{ ...base, id: 'a', name: 'a', shared: true, householdId: 'h1' },
		{ ...base, id: 'b', name: 'b', shared: true, householdId: 'h2' },
		{ ...base, id: 'c', name: 'c', shared: false, ownerUserId: 'u1', householdId: 'h1' },
		{ ...base, id: 'd', name: 'd', shared: false, ownerUserId: 'u2' }
	];
	it('keeps a Household’s Shared charges, or the User’s own', () => {
		expect(chargesInScope(charges, { householdId: 'h1', userId: 'u1' }).map((c) => c.id)).toEqual([
			'a'
		]);
		expect(chargesInScope(charges, { userId: 'u1' }).map((c) => c.id)).toEqual(['c']);
	});
});

describe('locale amounts and limits', () => {
	it('round-trips a KWD line with a comma decimal (fr)', () => {
		const s: Scenario = {
			id: 's',
			name: 'K',
			removeChargeIds: [],
			lines: [
				{
					id: 'l',
					name: 'Rent',
					kind: 'charge',
					amount: { minor: '1234567', currency: 'KWD' },
					schedule: { every: 1, unit: 'month', dayMode: 'fixed', start: '2026-01-01' }
				}
			],
			createdAt: '',
			updatedAt: ''
		};
		const draft = draftFromScenario(s, ',');
		expect(draft.lines[0].amount).toBe('1234,567');
		const res = draftToInput(draft, { decimal: ',' });
		expect(res.ok && res.body.lines?.[0].amount).toEqual({ minor: '1234567', currency: 'KWD' });
	});

	it('refuses too many lines and too large amounts', () => {
		const line = { ...emptyLine('EUR', '2026-01-01'), name: 'x', amount: '1' };
		expect(
			draftToInput({
				name: 'n',
				removeChargeIds: [],
				lines: Array.from({ length: 201 }, () => line)
			})
		).toEqual({ ok: false, error: { field: 'tooManyLines' } });
		expect(
			draftToInput({
				name: 'n',
				removeChargeIds: [],
				lines: [{ ...line, amount: '100000000000.01' }]
			})
		).toEqual({ ok: false, error: { field: 'amount', line: 0 } });
		expect(
			draftToInput({ name: 'n', removeChargeIds: [], lines: [{ ...line, amount: '100000000000' }] })
				.ok
		).toBe(true);
	});

	it('drops gone removals and flags a line replacing a gone charge', () => {
		const known = new Set(['a']);
		const line = { ...emptyLine('EUR', '2026-01-01'), name: 'x', amount: '1', chargeId: 'b' };
		const draft = { name: 'n', removeChargeIds: ['a', 'z'], lines: [line] };
		expect(goneCharges(draft, known)).toEqual({ removals: ['z'], lines: [0] });
		expect(draftToInput(draft, { known })).toEqual({
			ok: false,
			error: { field: 'goneLine', line: 0 }
		});
		const res = draftToInput({ ...draft, lines: [] }, { known });
		expect(res.ok && res.body.removeChargeIds).toEqual(['a']);
	});

	it('picks the most common account currency', () => {
		expect(mostCommonCurrency([])).toBeNull();
		expect(
			mostCommonCurrency([{ currency: 'USD' }, { currency: 'EUR' }, { currency: 'EUR' }])
		).toBe('EUR');
		expect(mostCommonCurrency([{ currency: 'USD' }, { currency: 'EUR' }])).toBe('USD');
	});
});
