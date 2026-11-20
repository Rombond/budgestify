import { describe, expect, it } from 'vitest';
import {
	ACCOUNT_ICON_NAMES,
	ACCOUNT_ICONS,
	accountIcon,
	DEFAULT_APPEARANCE,
	onColor
} from './account-icons.js';

describe('account icons', () => {
	it('knows the 20 icons of the API list', () => {
		expect(ACCOUNT_ICON_NAMES).toHaveLength(20);
		for (const n of ACCOUNT_ICON_NAMES) expect(accountIcon(n)).toBe(ACCOUNT_ICONS[n]);
	});

	it('falls back to the bank icon', () => {
		expect(accountIcon('rocket')).toBe(ACCOUNT_ICONS.landmark);
		expect(accountIcon(undefined)).toBe(ACCOUNT_ICONS.landmark);
	});

	it('picks a readable foreground', () => {
		expect(onColor('#ffffff')).toBe('#000000');
		expect(onColor('#1e3a8a')).toBe('#ffffff');
		expect(onColor('nope')).toBe('#ffffff');
	});
});

describe('default appearance', () => {
	it('uses a known icon and a valid colour for every type', () => {
		for (const d of Object.values(DEFAULT_APPEARANCE)) {
			expect(ACCOUNT_ICON_NAMES).toContain(d.icon);
			expect(d.color).toMatch(/^#[0-9a-f]{6}$/);
		}
	});
});
