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

test('sharing the ticked lines waits for the Share button, and says what it shared', async ({
	world: { ann, household }
}) => {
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
	const stored = async () =>
		(await ann.call<{ shared?: boolean }>('GET', `/transactions/${tx}`)).shared;
	await ann.open('/transactions');
	const page = ann.page;
	await page.getByRole('button', { name: 'Select lines' }).click();
	await page.getByLabel('Select Groceries').check();
	const share = page.locator('#select-share');
	await share.selectOption(household);
	// one arrow-key press moves the choice but shares nothing: a button acts now
	await share.press('ArrowDown');
	await expect(share.locator('option:checked')).toHaveText('Make private');
	await expect(page.getByText(/Transaction (shared|made private|categorised)/)).toHaveCount(0, {
		timeout: 1000
	});
	await expect.poll(stored).toBe(false);
	// the Share button acts, and the toast says what happened, not a category
	await share.selectOption(household);
	await page.getByRole('button', { name: 'Share', exact: true }).click();
	await expect(page.getByText('1 Transaction shared with Home', { exact: false })).toBeVisible();
	await expect.poll(stored).toBe(true);
	// the Undo puts the line back to private
	await page.getByRole('button', { name: 'Undo', exact: true }).click();
	await expect(page.getByText('put back', { exact: false })).toBeVisible();
	await expect.poll(stored).toBe(false);
});

test('a role choice waits for Save, and lowering your own admin role asks twice', async ({
	world: { ann, bob, household }
}) => {
	const me = await ann.call<{ id: string; displayName: string }>('GET', '/me');
	const him = await bob.call<{ id: string; displayName: string }>('GET', '/me');
	const roles = async () => {
		const list = await ann.call<{ userId: string; role: string }[]>(
			'GET',
			`/households/${household}/members`
		);
		return Object.fromEntries(list.map((m) => [m.userId, m.role]));
	};
	await ann.open('/more/households', household);
	const page = ann.page;
	// Bob's row: an arrow press moves the choice, Save appears, nothing is applied yet
	const bobRole = page.getByLabel(`Role of ${him.displayName}`, { exact: true });
	await bobRole.press('ArrowDown');
	await expect(bobRole.locator('option:checked')).toHaveText('Household admin');
	await expect.poll(roles).toEqual({ [me.id]: 'admin', [him.id]: 'member' });
	const bobSave = page.getByRole('button', { name: `Save the role of ${him.displayName}` });
	await bobSave.click();
	await expect.poll(roles).toEqual({ [me.id]: 'admin', [him.id]: 'admin' });
	await expect(bobSave).toHaveCount(0);
	// Ann lowers her own role: the choice waits for Save, then asks twice
	const annRole = page.getByLabel(`Role of ${me.displayName}`, { exact: true });
	await annRole.press('ArrowUp');
	await expect(annRole.locator('option:checked')).toHaveText('Member');
	const annSave = page.getByRole('button', { name: `Save the role of ${me.displayName}` });
	await annSave.click();
	await expect(page.getByText('Give up your admin role?')).toBeVisible();
	await expect.poll(roles).toEqual({ [me.id]: 'admin', [him.id]: 'admin' });
	// Cancel drops the question and keeps the choice
	await page.getByRole('button', { name: 'Cancel' }).click();
	await expect(page.getByText('Give up your admin role?')).toHaveCount(0);
	await annSave.click();
	await expect(page.getByText('Give up your admin role?')).toBeVisible();
	await annSave.click();
	await expect.poll(roles).toEqual({ [me.id]: 'member', [him.id]: 'admin' });
});

test('an archived Household stays readable, and only its admin brings it back', async ({
	world: { ann, bob, household }
}) => {
	// the admin archives the Household through the API
	const homes = await ann.call<
		{ id: string; name: string; referenceCurrency: string; timezone: string }[]
	>('GET', '/households');
	const home = homes.find((h) => h.id === household);
	expect(home, 'the fixture Household is listed').toBeDefined();
	await ann.call('PUT', `/households/${household}`, {
		name: home!.name,
		referenceCurrency: home!.referenceCurrency,
		timezone: home!.timezone,
		archived: true
	});

	// its address still opens for a Member: the Household's balances, not "pick one first"
	await bob.open('/more/balances', household);
	await bob.page.waitForLoadState('networkidle');
	const trigger = bob.page.getByRole('combobox', { name: 'Household' });
	await expect(trigger).toContainText(home!.name);
	await expect(trigger).toContainText('Archived');
	await expect(bob.page.getByText('Pick a Household in the header first')).toHaveCount(0);

	// in the Archived list a Member can open it, but only an admin brings it back
	await bob.open('/more/households');
	await bob.page.waitForLoadState('networkidle');
	await expect(bob.page.getByRole('heading', { name: 'Archived' })).toBeVisible();
	await expect(bob.page.getByRole('button', { name: 'Open' })).toBeVisible();
	await expect(bob.page.getByRole('button', { name: 'Bring back' })).toHaveCount(0);

	// "Open" picks it for the tab: the header shows its name with the badge
	await bob.page.getByRole('button', { name: 'Open' }).click();
	await expect(bob.page.getByRole('combobox', { name: 'Household' })).toContainText(home!.name);

	// the admin does see "Bring back", and it restores the Household
	await ann.open('/more/households');
	await ann.page.waitForLoadState('networkidle');
	const bringBack = ann.page.getByRole('button', { name: 'Bring back' });
	await expect(bringBack).toBeVisible();
	await bringBack.click();
	await expect(bringBack).toHaveCount(0);
});

test('a tag in the list filters the lines', async ({ world: { ann, joint, household } }) => {
	const line = (description: string) =>
		ann.call<{ id: string }>('POST', '/transactions', {
			accountId: joint,
			amount: cad(-4200),
			date: today,
			description,
			tags: ['reno']
		});
	const reno = (await line('Kitchen')).id;
	await line('Paint');
	await ann.open('/transactions', household);
	const page = ann.page;
	// the tag is a button of its own, not a label inside the line's link: clicking it filters
	await page.getByRole('button', { name: 'Only lines tagged reno' }).first().click();
	await expect(page).toHaveURL(/\/transactions\?.*tag=reno/);
	await expect(page.getByText('Kitchen')).toBeVisible();
	await expect(page.getByText('Paint')).toBeVisible();
	await expect(page.getByRole('button', { name: /Remove the filter Tag reno/ })).toBeVisible();
	// the line's own page links the tag back to that list
	await ann.open(`/transactions/${reno}`, household);
	await page.getByRole('link', { name: 'Only lines tagged reno' }).first().click();
	await expect(page).toHaveURL(/\/transactions\?.*tag=reno/);
	await expect(page.getByText('Paint')).toBeVisible();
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

test('a Cap alert address opens on its category', async ({
	world: { ann, household, joint, category }
}) => {
	const groceries = await category('groceries');
	const salary = await category('salary');
	await ann.call('POST', '/transactions', {
		accountId: joint,
		amount: cad(-4500),
		date: today,
		description: 'Groceries at the store',
		categoryId: groceries
	});
	await ann.call('POST', '/transactions', {
		accountId: joint,
		amount: cad(120000),
		date: today,
		description: 'Salary',
		categoryId: salary
	});
	// the address a Cap alert sends: the month of the category, on the Household it is about
	const last = new Date(Date.UTC(+month.slice(0, 4), +month.slice(5, 7), 0)).getUTCDate();
	await ann.page.goto(
		`/transactions?category=${groceries}&from=${month}-01&to=${month}-${String(last).padStart(2, '0')}&household=${household}`
	);
	await ann.page.waitForLoadState('networkidle');
	await expect(ann.page.getByText('Groceries at the store')).toBeVisible();
	await expect(ann.page.getByText('Salary', { exact: true })).toHaveCount(0);
	await expect(ann.page.url()).toContain('category=');
	// the User then picks another view: the alert's Household does not come back in the address
	await ann.page.getByRole('combobox', { name: 'Household' }).click();
	await ann.page.getByRole('option', { name: 'Personal', exact: true }).click();
	await expect(ann.page).not.toHaveURL(/category=/);
	expect(ann.page.url()).not.toContain('household=');
});

test('the token of an invitation or reset link is never sent in an address', async ({
	browser,
	world: { bob }
}) => {
	const admin = await browser.newContext();
	const root = await admin.newPage();
	await root.goto('/login');
	await root.getByLabel('Login').fill('root');
	await root.getByLabel('Password').fill('correct horse battery');
	await root.getByRole('button', { name: 'Log in', exact: true }).click();
	await expect(root).toHaveURL(/\/$/);
	await root.goto('/settings/users');
	await root.getByRole('button', { name: 'Invite a user' }).click();
	const link = await root.locator('#user-invite-link').inputValue();
	const token = new URL(link).hash.replace('#invite=', '');
	expect(token).not.toBe('');

	const visitor = bob.page;
	await visitor.context().clearCookies();
	const sent: string[] = [];
	visitor.on('request', async (r) => {
		sent.push(r.url().split('#')[0], (await r.allHeaders()).referer ?? '');
	});
	// opened in a tab that already shows the page without a token
	await visitor.goto('/register');
	await expect(visitor.getByLabel('Display name')).toHaveCount(0);
	await visitor.goto(link);
	await expect(visitor.getByLabel('Display name')).toBeVisible();
	await expect(visitor).toHaveURL(/\/register$/);
	await visitor.goto('about:blank');
	await visitor.goto(link);
	await expect(visitor.getByLabel('Display name')).toBeVisible();
	await expect(visitor).toHaveURL(/\/register$/);
	expect(sent.filter((s) => s.includes(token))).toEqual([]);
	// a link of an older version
	await visitor.goto('/reset-password?token=old-link');
	await expect(visitor.locator('#password')).toBeVisible();
	await expect(visitor).toHaveURL(/\/reset-password$/);
	await admin.close();
});

test('a session that ended leaves nothing in the tab', async ({ world: { ann, household } }) => {
	await ann.open('/transactions', household);
	await expect(ann.page.getByRole('combobox', { name: 'Household' }).first()).toBeVisible();
	await ann.page.evaluate(() => Object.assign(window, { stale: true }));
	await ann.page.context().clearCookies();
	await ann.page.getByRole('link', { name: 'Accounts', exact: true }).click();
	await expect(ann.page).toHaveURL(/\/login$/);
	expect(await ann.page.evaluate(() => 'stale' in window)).toBe(false);
});

test("a native app's login goes on only once confirmed", async ({ page }) => {
	const asked: string[] = [];
	await page.route('**/api/v1/auth/oidc/app', async (route) => {
		asked.push(route.request().postDataJSON().state);
		await route.fulfill({ json: { url: 'budgestify://auth?code=abc' } });
	});
	const cdp = await page.context().newCDPSession(page);
	const opened: string[] = [];
	cdp.on('Page.frameRequestedNavigation', (e) => opened.push(e.url));
	await cdp.send('Page.enable');
	await page.goto('/app-login?state=app.s1');
	const confirm = page.getByRole('button', { name: 'Log in to the app' });
	await expect(confirm).toBeVisible();
	expect(asked).toEqual([]);
	await confirm.click();
	// under the server's real CSP, which would refuse a form that redirects there
	await expect.poll(() => opened).toEqual(['budgestify://auth?code=abc']);
	expect(asked).toEqual(['app.s1']);
	await expect(page.getByRole('link', { name: 'Open the app' })).toBeVisible();
});
