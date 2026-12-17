import AxeBuilder from '@axe-core/playwright';
import { cad, expect, month, test, today } from './fixtures.js';

test('a Personal charge is set, then cleared', async ({ world: { ann, joint, household } }) => {
	const me = await ann.call<{ id: string }>('GET', '/me');
	const tx = await ann.call<{ id: string }>('POST', '/transactions', {
		accountId: joint,
		amount: cad(-5000),
		date: today,
		description: 'Bike'
	});
	const stored = async () =>
		(await ann.call<{ personalChargeUserId?: string }>('GET', `/transactions/${tx.id}`))
			.personalChargeUserId;
	for (const choice of [me.id, '']) {
		await ann.open(`/transactions/${tx.id}`, household);
		const charge = ann.page.getByLabel('Personal charge', { exact: false }).first();
		await expect(charge.locator('option')).toHaveCount(3);
		await charge.selectOption(choice);
		await ann.page.getByRole('button', { name: 'Save' }).click();
		await expect.poll(stored).toBe(choice || undefined);
	}
});

test('a Cashflow node opens the lines it counted', async ({
	world: { ann, joint, household, category }
}) => {
	const line = (minor: number, categoryId: string, description: string) =>
		ann.call('POST', '/transactions', {
			accountId: joint,
			amount: cad(minor),
			date: today,
			description,
			categoryId
		});
	await line(300000, await category('salary'), 'Pay');
	await line(-4000, await category('groceries'), 'Market');
	await line(-1500, await category('restaurants'), 'Lunch');
	await line(-900, await category('fuel'), 'Gas');
	await ann.open(`/cashflow?month=${month}`, household);
	const food = ann.page.getByRole('link', { name: /^Food: .*55\.00/ });
	await food.focus(); // the diagram scrolls sideways on a phone
	await ann.page.keyboard.press('Enter');
	await expect(ann.page).toHaveURL(/\/transactions\?.*category=/);
	await expect(ann.page.getByText('Market')).toBeVisible();
	await expect(ann.page.getByText('Lunch')).toBeVisible();
	await expect(ann.page.getByText('Gas')).toHaveCount(0);
});

test('a category is created from the Transaction form', async ({ world: { ann, household } }) => {
	await ann.open('/transactions/new', household);
	const page = ann.page;
	await page.getByLabel('Category', { exact: true }).selectOption({ label: 'New category…' });
	await page.getByLabel('Name', { exact: true }).fill('Daycare');
	await page.getByRole('button', { name: 'Create', exact: true }).click();
	await expect(page.getByLabel('Category', { exact: true }).locator('option:checked')).toHaveText(
		/Daycare/
	);
});

test('a bank is linked and its lines arrive', async ({ world: { ann } }) => {
	const c = await ann.call<{ id: string; accounts: { externalId: string; currency?: string }[] }>(
		'POST',
		'/connections',
		{ publicToken: 'fake-1' }
	);
	await ann.call('PUT', `/connections/${c.id}/accounts`, {
		mappings: c.accounts.map((a) =>
			a.externalId.endsWith('-chequing')
				? { externalId: a.externalId, newAccount: { name: 'Chequing' } }
				: { externalId: a.externalId, ignore: true }
		)
	});
	await ann.call('POST', `/connections/${c.id}/sync`);
	await ann.open('/transactions');
	await expect(ann.page.getByText('Grocery store')).toBeVisible();
});

test('a Shared expense is settled by one and confirmed by the other', async ({
	world: { ann, bob, household }
}) => {
	const { id: card } = await ann.call<{ id: string }>('POST', '/accounts', {
		name: 'Card',
		type: 'checking',
		currency: 'CAD',
		openingBalance: cad(0)
	});
	await ann.call('POST', '/transactions', {
		accountId: card,
		amount: cad(-10000),
		date: today,
		description: 'Groceries',
		householdId: household,
		shared: true
	});
	await bob.open('/more/balances', household);
	await bob.page.getByRole('button', { name: 'I paid' }).first().click();
	await expect(bob.page.getByText('Payment recorded', { exact: false })).toBeVisible();
	await ann.open('/more/balances', household);
	await ann.page.getByRole('button', { name: 'Confirm received' }).first().click();
	const balances = async () =>
		(
			await ann.call<{ members: { net: { minor: string } }[] }>(
				'GET',
				`/households/${household}/balances`
			)
		).members.map((m) => Number(m.net.minor));
	await expect.poll(balances).toEqual([0, 0]);
});

test('a debtor links the payment line to the Settlement, and it stops counting as spending', async ({
	world: { ann, bob, household }
}) => {
	// ann pays a 100.00 Shared expense, so bob owes her 50.00
	const { id: annCard } = await ann.call<{ id: string }>('POST', '/accounts', {
		name: 'Card',
		type: 'checking',
		currency: 'CAD',
		openingBalance: cad(0)
	});
	await ann.call('POST', '/transactions', {
		accountId: annCard,
		amount: cad(-10000),
		date: today,
		description: 'Groceries',
		householdId: household,
		shared: true
	});
	// bob's personal Account, holding the outflow of his payment
	const { id: bobCard } = await bob.call<{ id: string }>('POST', '/accounts', {
		name: 'Bob Card',
		type: 'checking',
		currency: 'CAD',
		openingBalance: cad(0)
	});
	const payment = await bob.call<{ id: string }>('POST', '/transactions', {
		accountId: bobCard,
		amount: cad(-5000),
		date: today,
		description: 'Rent payment'
	});
	// bob records the Settlement he owes, then links the line that shows it
	await bob.open('/more/balances', household);
	await bob.page.getByRole('button', { name: 'I paid' }).first().click();
	await expect(bob.page.getByText('Payment recorded', { exact: false })).toBeVisible();
	await bob.page.getByRole('button', { name: 'Link a transaction' }).first().click();
	// his own -50.00 outflow is offered, not "none of your own lines fits"
	await expect(bob.page.getByRole('button', { name: 'Use', exact: true }).first()).toBeVisible();
	await bob.page.getByRole('button', { name: 'Use', exact: true }).first().click();
	await expect(bob.page.getByText('Payment linked', { exact: false })).toBeVisible();
	// the line is now the Settlement's payment, so it leaves the spending it was counted in
	const [settlement] = await bob.call<{ paidTransactionId?: string }[]>(
		'GET',
		`/households/${household}/settlements`
	);
	expect(settlement.paidTransactionId).toBe(payment.id);
});

test('a linked Settlement line can be unlinked and re-linked', async ({
	world: { ann, bob, household }
}) => {
	const me = await ann.call<{ id: string }>('GET', '/me');
	const him = await bob.call<{ id: string }>('GET', '/me');
	const { id: card } = await ann.call<{ id: string }>('POST', '/accounts', {
		name: 'Card',
		type: 'checking',
		currency: 'CAD',
		openingBalance: cad(0)
	});
	const { id: tx } = await ann.call<{ id: string }>('POST', '/transactions', {
		accountId: card,
		amount: cad(-10000),
		date: today,
		description: 'Groceries'
	});
	const { id: st } = await ann.call<{ id: string }>(
		'POST',
		`/households/${household}/settlements`,
		{
			fromMemberId: me.id,
			toMemberId: him.id,
			amount: cad(10000),
			date: today
		}
	);
	// the debtor links their own outflow: it stops counting as spending
	await ann.call('PUT', `/settlements/${st}/match`, { transactionId: tx });
	const settlement = async () => {
		const list = await ann.call<{ paidTransactionId?: string; status: string; id: string }[]>(
			'GET',
			`/households/${household}/settlements`
		);
		const s = list.find((x) => x.id === st);
		return { paidTransactionId: s?.paidTransactionId, status: s?.status };
	};
	await expect.poll(settlement).toEqual({ paidTransactionId: tx, status: 'paid' });
	await ann.open('/more/balances', household);
	const unlinkButton = ann.page.getByRole('button', { name: 'Unlink the transaction' });
	await expect(unlinkButton).toBeVisible();
	await unlinkButton.click();
	await expect(ann.page.getByText('Transaction unlinked', { exact: false })).toBeVisible();
	// the line is free again: the Settlement keeps its status, and another link works
	await expect.poll(settlement).toEqual({ paidTransactionId: undefined, status: 'paid' });
	await expect(unlinkButton).toHaveCount(0);
	await ann.call('PUT', `/settlements/${st}/match`, { transactionId: tx });
	await expect.poll(settlement).toEqual({ paidTransactionId: tx, status: 'paid' });
});

test('the main screens have no serious accessibility defect', async ({
	world: { ann, household }
}) => {
	for (const path of ['/', '/transactions', '/accounts', '/budget', '/recurring', '/cashflow']) {
		await ann.open(path, household);
		await expect(ann.page.getByRole('heading', { level: 1 })).toBeVisible();
		await ann.page.waitForLoadState('networkidle');
		const { violations } = await new AxeBuilder({ page: ann.page }).analyze();
		const serious = violations
			.filter((v) => v.impact === 'serious' || v.impact === 'critical')
			.map((v) => `${path}: ${v.id} (${v.nodes.map((x) => x.target.join(' ')).join(', ')})`);
		expect(serious).toEqual([]);
	}
});
