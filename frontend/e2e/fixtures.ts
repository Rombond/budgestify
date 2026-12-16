// Data through the API, so that each journey only clicks what it is about.
import { test as base, expect, type APIRequestContext, type Page } from '@playwright/test';

export const month = new Date().toISOString().slice(0, 7);
/** A day of this month that is never in the future. */
export const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Toronto' }).format();

export class Person {
	constructor(
		readonly page: Page,
		readonly name: string
	) {}

	async call<T = Record<string, unknown>>(
		method: string,
		path: string,
		data?: unknown
	): Promise<T> {
		const res = await (this.page.request as APIRequestContext).fetch(`/api/v1${path}`, {
			method,
			data,
			headers: {
				Origin: new URL(this.page.url() === 'about:blank' ? base_() : this.page.url()).origin
			}
		});
		expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`).toBe(true);
		const body = await res.text(); // empty for a 202 or a 204
		return (body ? JSON.parse(body) : undefined) as T;
	}

	/** Opens a page on a Household ("personal" for the personal view). */
	async open(path: string, household = 'personal') {
		const sep = path.includes('?') ? '&' : '?';
		await this.page.goto(`${path}${sep}household=${household}`);
	}
}
const base_ = () => 'http://localhost:18090';

export type World = {
	ann: Person;
	bob: Person;
	household: string;
	joint: string;
	category: (key: string) => Promise<string>;
};

const password = 'correct horse battery';

export const test = base.extend<{ world: World }>({
	// two people in a new Household with a joint Account: each test has its own, the server is shared
	world: async ({ page, browser }, use) => {
		// a failed test restarts the worker but not the server: nothing is remembered here
		const id = Date.now().toString(36);
		const ann = new Person(page, `ann${id}`);
		const other = await browser.newContext();
		const bob = new Person(await other.newPage(), `bob${id}`);
		const rootContext = await browser.newContext();
		const root = new Person(await rootContext.newPage(), 'root');
		const { setupRequired } = await root.call<{ setupRequired: boolean }>('GET', '/auth/providers');
		const account = { login: root.name, password };
		if (setupRequired)
			await root.call('POST', '/auth/register', {
				...account,
				displayName: 'Root',
				locale: 'en-CA'
			});
		else await root.call('POST', '/auth/login', account);
		const register = async (p: Person) => {
			const { token } = await root.call<{ token: string }>('POST', '/invitations', {});
			await p.call('POST', '/auth/register', {
				login: p.name,
				displayName: p.name,
				password,
				locale: 'en-CA',
				invitation: token
			});
		};
		await register(ann);
		await register(bob);
		await rootContext.close();
		const { id: household } = await ann.call<{ id: string }>('POST', '/households', {
			name: 'Home',
			referenceCurrency: 'CAD',
			timezone: 'America/Toronto'
		});
		await ann.call('POST', `/households/${household}/invitations`, { login: bob.name });
		const [invite] = await bob.call<{ id: string }[]>('GET', '/me/household-invitations');
		await bob.call('POST', `/me/household-invitations/${invite.id}/accept`);
		const { id: joint } = await ann.call<{ id: string }>('POST', '/accounts', {
			householdId: household,
			name: 'Joint',
			type: 'checking',
			currency: 'CAD',
			openingBalance: cad(0)
		});
		const category = async (key: string) => {
			type Node = { id: string; key?: string; children: Node[] };
			const find = (l: Node[]): string | undefined =>
				l.map((c) => (c.key === key ? c.id : find(c.children))).find(Boolean);
			const tree = await ann.call<Node[]>('GET', `/categories?householdId=${household}`);
			return find(tree)!;
		};
		await use({ ann, bob, household, joint, category });
		await other.close();
	}
});

export const cad = (minor: number) => ({ minor: String(minor), currency: 'CAD' });
export { expect };
