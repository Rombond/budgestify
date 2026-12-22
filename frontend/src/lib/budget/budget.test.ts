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
import { monthRange, nodeQuery, shareOf } from './cashflow.js';
import { LABEL_ROOM, layoutCashflow, levels } from './sankey.js';
import { firstDay, monthFromParams, monthOf, shiftMonth, validMonth } from './month.js';
import {
	byCurrency,
	comparisonBody,
	isFutureMonth,
	manualEntries,
	medianMonths,
	seedManual,
	tone
} from './whatif.js';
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
		categories: [{ categoryId: 'food', amount: eur('45000') }],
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
				],
				categories: [{ categoryId: 'food', amount: eur('45000') }]
			}
		});
	});

	it('checks category overrides: a category, a known currency, a non-negative amount, once each', () => {
		const base = { name: 'n', removeChargeIds: [], lines: [] };
		const cat = { key: 'k', categoryId: 'food', amount: '10', currency: 'EUR' };
		const body = (categories: (typeof cat)[]) => draftToInput({ ...base, categories });
		expect(body([{ ...cat, amount: '0' }])).toMatchObject({ ok: true });
		expect(body([{ ...cat, categoryId: '' }])).toEqual({
			ok: false,
			error: { field: 'catCategory', line: 0 }
		});
		expect(body([{ ...cat, amount: '-1' }])).toEqual({
			ok: false,
			error: { field: 'catAmount', line: 0 }
		});
		expect(body([{ ...cat, currency: 'ZZZ' }])).toEqual({
			ok: false,
			error: { field: 'catCurrency', line: 0 }
		});
		expect(body([cat, { ...cat, key: 'k2' }])).toEqual({
			ok: false,
			error: { field: 'catDuplicate', line: 1 }
		});
		expect(body([cat, { ...cat, key: 'k2', currency: 'USD' }])).toMatchObject({ ok: true });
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
			{ name: ' Plan ', removeChargeIds: [], lines: [line], categories: [] },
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
			draftToInput({
				name: 'n',
				removeChargeIds: removes,
				lines: [{ ...ok, ...patch }],
				categories: []
			});
		expect(draftToInput({ name: ' ', removeChargeIds: [], lines: [], categories: [] })).toEqual({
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
			currentAmount: eur('250000'),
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
				currentAmount: eur('-1234'),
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
		currentAmount: eur('-100'),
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
			categories: [],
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
				lines: Array.from({ length: 201 }, () => line),
				categories: []
			})
		).toEqual({ ok: false, error: { field: 'tooManyLines' } });
		expect(
			draftToInput({
				name: 'n',
				removeChargeIds: [],
				lines: [{ ...line, amount: '100000000000.01' }],
				categories: []
			})
		).toEqual({ ok: false, error: { field: 'amount', line: 0 } });
		expect(
			draftToInput({
				name: 'n',
				removeChargeIds: [],
				lines: [{ ...line, amount: '100000000000' }],
				categories: []
			}).ok
		).toBe(true);
	});

	it('drops gone removals and flags a line replacing a gone charge', () => {
		const known = new Set(['a']);
		const line = { ...emptyLine('EUR', '2026-01-01'), name: 'x', amount: '1', chargeId: 'b' };
		const draft = { name: 'n', removeChargeIds: ['a', 'z'], lines: [line], categories: [] };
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

describe('what-if comparison', () => {
	const row = (
		kind: 'income' | 'charge',
		categoryId: string | undefined,
		b: string,
		s: string
	) => ({
		kind,
		...(categoryId ? { categoryId } : {}),
		baseline: eur(b),
		scenario: eur(s),
		delta: eur(String(BigInt(s) - BigInt(b)))
	});

	it('only a month after the current one needs a baseline choice', () => {
		const now = new Date(2026, 10, 18);
		expect(isFutureMonth('2026-12', now)).toBe(true);
		expect(isFutureMonth('2026-11', now)).toBe(false);
		expect(isFutureMonth('2025-12', now)).toBe(false);
		const manual = { mode: 'manual' as const, months: 3, entries: [] };
		expect(comparisonBody('2026-11', manual, now)).toEqual({ month: '2026-11' });
		expect(comparisonBody('2027-01', manual, now)).toEqual({
			month: '2027-01',
			baseline: { mode: 'manual', entries: [] }
		});
		expect(comparisonBody('2027-01', { ...manual, mode: 'medians' }, now)).toEqual({
			month: '2027-01',
			baseline: { mode: 'medians', months: 3 }
		});
	});

	it('reads entered numbers with the decimal separator, skips blanks and refuses bad ones', () => {
		const res = manualEntries(
			{ 'charge:food': '400,50', 'income:': '3 000', 'charge:rent': ' ' },
			'EUR',
			','
		);
		expect(res).toEqual({
			ok: true,
			entries: [
				{ kind: 'charge', categoryId: 'food', amount: eur('40050') },
				{ kind: 'income', amount: eur('300000') }
			]
		});
		expect(manualEntries({ 'charge:food': '-1' }, 'EUR')).toEqual({
			ok: false,
			error: { key: 'charge:food' }
		});
		expect(manualEntries({ 'charge:food': 'abc' }, 'EUR')).toMatchObject({ ok: false });
		expect(manualEntries({ 'charge:food': '1' }, 'ZZZ')).toMatchObject({ ok: false });
	});

	it('seeds the manual numbers from the medians shown', () => {
		const rows = [
			row('charge', 'food', '40050', '0'),
			row('income', undefined, '300000', '300000')
		];
		expect(seedManual(rows, 'EUR', ',')).toEqual({ 'charge:food': '400,50', 'income:': '3000,00' });
		expect(seedManual(rows, 'USD')).toEqual({});
	});

	it('checks the number of months of a median', () => {
		expect(medianMonths('6')).toBe(6);
		expect(medianMonths('24')).toBe(24);
		expect(medianMonths('0')).toBeNull();
		expect(medianMonths('25')).toBeNull();
		expect(medianMonths('2.5')).toBeNull();
	});

	it('groups rows by currency and tells good news from bad', () => {
		const usd = {
			...row('charge', 'food', '100', '50'),
			baseline: { minor: '100', currency: 'USD' }
		};
		const c = {
			month: '2026-12',
			basis: 'medians' as const,
			monthsUsed: 6,
			rows: [row('income', 'pay', '10', '10'), row('charge', 'food', '5', '6'), usd],
			totals: [],
			ignoredChargeIds: [],
			ignoredCategoryIds: []
		};
		const groups = byCurrency(c);
		expect(groups.map((g) => [g.currency, g.income.length, g.spending.length])).toEqual([
			['EUR', 1, 1],
			['USD', 0, 1]
		]);
		expect(tone('charge', -5n)).toBe('good');
		expect(tone('charge', 5n)).toBe('bad');
		expect(tone('income', 5n)).toBe('good');
		expect(tone('leftOver', -5n)).toBe('bad');
		expect(tone('income', 0n)).toBe('none');
	});
});

describe('cashflow diagram', () => {
	const flow = {
		income: eur('300000'),
		expenses: eur('200000'),
		nodes: [
			{ id: 'i1', kind: 'income' as const, categoryId: 'salary' },
			{ id: 'i2', kind: 'income' as const, categoryId: 'bonus' },
			{ id: 'b', kind: 'budget' as const },
			{ id: 'e1', kind: 'expense' as const, categoryId: 'food' },
			{ id: 'e2', kind: 'expense' as const, categoryId: 'groceries' },
			{ id: 'e3', kind: 'expense' as const, categoryId: 'market' },
			{ id: 'e4', kind: 'expense' as const },
			{ id: 's', kind: 'savings' as const }
		],
		links: [
			{ source: 'i1', target: 'b', amount: eur('300000') },
			{ source: 'i2', target: 'i1', amount: eur('50000') },
			{ source: 'b', target: 'e1', amount: eur('150000') },
			{ source: 'e1', target: 'e2', amount: eur('120000') },
			{ source: 'e2', target: 'e3', amount: eur('20000') },
			{ source: 'b', target: 'e4', amount: eur('50000') },
			{ source: 'b', target: 's', amount: eur('100000') }
		]
	};

	it('has one column per category level of the month', () => {
		expect(Object.fromEntries(levels(flow))).toEqual({
			i2: -2,
			i1: -1,
			b: 0,
			e1: 1,
			e4: 1,
			s: 1,
			e2: 2,
			e3: 3
		});
		const shallow = {
			nodes: flow.nodes.filter((n) => ['i1', 'b', 'e4'].includes(n.id)),
			links: flow.links.filter((l) => l.source === 'i1' || l.target === 'e4')
		};
		expect(new Set(layoutCashflow(shallow, 900, 100).nodes.map((n) => n.column)).size).toBe(3);
	});

	it('gives a parent its whole subtree and widens for its columns', () => {
		const { nodes, links, width } = layoutCashflow(flow, 300, 100);
		expect(nodes.find((n) => n.id === 'e1')?.amount.minor).toBe('150000');
		expect(nodes.find((n) => n.id === 'i1')?.amount.minor).toBe('300000');
		expect(width).toBeGreaterThan(300);
		expect(Math.max(...nodes.map((n) => n.x))).toBeLessThan(width - 100);
		expect(links.find((l) => l.source === 'i2')?.subject).toBe('i2');
		expect(links.find((l) => l.source === 'e1')?.subject).toBe('e2');
	});

	it('keeps room for the labels of the first and last nodes, however thin', () => {
		const thin = Array.from({ length: 12 }, (_, i) => `t${i}`);
		const { nodes, height } = layoutCashflow(
			{
				nodes: [
					{ id: 'b', kind: 'budget' },
					{ id: 'big', kind: 'expense' },
					...thin.map((id) => ({ id, kind: 'expense' as const }))
				],
				links: ['big', ...thin].map((target) => ({
					source: 'b',
					target,
					amount: eur(target === 'big' ? '1000000' : '1')
				}))
			},
			900,
			100
		);
		for (const n of nodes) {
			expect(n.y).toBeGreaterThanOrEqual(LABEL_ROOM);
			expect(n.y + n.height).toBeLessThanOrEqual(height - LABEL_ROOM + 0.001);
		}
	});

	it('gives shares of spending and of income', () => {
		expect(shareOf(flow, { kind: 'expense' }, eur('150000'))).toBe(0.75);
		expect(shareOf(flow, { kind: 'income' }, eur('50000'))).toBe(0.167);
		expect(shareOf(flow, { kind: 'savings' }, eur('100000'))).toBeNull();
	});

	it('finds the Transactions behind a node', () => {
		expect(nodeQuery(flow.nodes[3], '2026-11')).toBe(
			'from=2026-11-01&to=2026-11-30&category=food&owner=me&transfers=0'
		);
		expect(nodeQuery(flow.nodes[3], '2026-11', 'h')).toContain('owner=shared');
		expect(nodeQuery(flow.nodes[6], '2026-11')).toBe(
			'from=2026-11-01&to=2026-11-30&uncategorised=1&owner=me&sign=out&transfers=0'
		);
		expect(nodeQuery({ kind: 'expense_other' }, '2026-11')).toBeNull();
	});

	it('finds the first and last day of a month', () => {
		expect(monthRange('2026-02')).toEqual({ from: '2026-02-01', to: '2026-02-28' });
		expect(monthRange('2028-02').to).toBe('2028-02-29');
		expect(monthRange('2026-12').to).toBe('2026-12-31');
	});
});
