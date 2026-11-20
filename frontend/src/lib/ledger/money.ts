// Amount entry for the ledger screens: what the User types becomes an integer of minor units (ADR 0001), never a
// float. The minor-unit digits come from the server's ISO 4217 table (generated, see `make generate`), not from
// Intl/CLDR, which differ for some currencies (HUF, IQD…). Display goes through formatMoney in #lib/i18n/format.js.
import type { components } from '#lib/api/schema.js';
import DIGITS from '#lib/api/currency-digits.json';

export type Money = components['schemas']['Money'];

const INT64_MAX = 9223372036854775807n;
const table: Record<string, number> = DIGITS;

/** The ISO 4217 minor-unit digits of a currency the server knows (2 for EUR and HUF, 0 for JPY, 3 for IQD). */
export function minorDigits(currency: string): number | undefined {
	return Object.hasOwn(table, currency) ? table[currency] : undefined;
}

/** Whether the server accepts this currency code. */
export function knownCurrency(currency: string): boolean {
	return minorDigits(currency) !== undefined;
}

/**
 * Parses a typed amount into minor units of currency: "12", "12.5", "1 234,56", "1,234.56", "-3.10". Spaces are
 * grouping; with both "." and "," the last one is the decimal separator. A lone separator is decimal, except
 * that "1,234" or "1.234" in a 3-digit currency is ambiguous: it is read with `decimal` (the language's decimal
 * separator; the other one is then grouping), or refused without it. Returns null when the text is not an
 * amount, has more decimals than the currency allows, does not fit in 64 bits, or the currency is unknown.
 */
export function parseAmount(input: string, currency: string, decimal?: '.' | ','): bigint | null {
	const digits = minorDigits(currency);
	if (digits === undefined) return null;
	const m = /^([+-]?)([\d.,]*)$/.exec(input.replace(/[\s\u00a0\u202f]/g, ''));
	if (!m) return null;
	const [, sign, body] = m;
	const dot = body.lastIndexOf('.');
	const comma = body.lastIndexOf(',');
	let sep: '.' | ',' | null = null;
	if (dot >= 0 && comma >= 0) sep = dot > comma ? '.' : ',';
	else if (dot >= 0 || comma >= 0) {
		const c = dot >= 0 ? '.' : ',';
		const count = body.split(c).length - 1;
		if (count > 1) sep = null;
		else if (digits === 3 && body.length - body.indexOf(c) - 1 === 3) {
			if (!decimal) return null;
			sep = c === decimal ? c : null;
		} else sep = c;
	}
	let whole = body;
	let frac = '';
	if (sep) {
		const i = body.lastIndexOf(sep);
		whole = body.slice(0, i);
		frac = body.slice(i + 1);
	}
	if (!/^\d*$/.test(frac)) return null;
	if (!/^\d*$/.test(whole)) {
		// grouping: 1 to 3 digits, then groups of 3, all with the same separator (not the decimal one)
		const g = whole.replace(/\d/g, '')[0];
		if (g === sep || !new RegExp(`^\\d{1,3}(\\${g}\\d{3})+$`).test(whole)) return null;
		whole = whole.replaceAll(g, '');
	}
	if (!whole && !frac) return null;
	if (frac.length > digits) return null;
	const minor = BigInt((whole || '0') + frac.padEnd(digits, '0'));
	if (minor > (sign === '-' ? INT64_MAX + 1n : INT64_MAX)) return null;
	return sign === '-' ? -minor : minor;
}

/** The API's Money for an amount in minor units (as a string, so no precision is lost in JSON). */
export function toMoney(minor: bigint, currency: string): Money {
	return { minor: minor.toString(), currency };
}

/** Minor units of an API Money. */
export function minorOf(m: Money): bigint {
	return BigInt(m.minor);
}

/**
 * The exact decimal string of an amount ("-12.50"), with no grouping or symbol: for an input field, and for
 * Intl (which formats decimal strings exactly). An unknown currency is treated as 2 digits.
 */
export function amountInput(minor: bigint, currency: string): string {
	const digits = minorDigits(currency) ?? 2;
	const neg = minor < 0n;
	const abs = (neg ? -minor : minor).toString().padStart(digits + 1, '0');
	const s = digits === 0 ? abs : `${abs.slice(0, -digits)}.${abs.slice(-digits)}`;
	return (neg ? '-' : '') + s;
}

/**
 * The amount for an input field in the language's decimal separator ("12,50" in French), so that parseAmount with
 * the same separator reads it back exactly, including "12,500" in a 3-digit currency.
 */
export function amountText(minor: bigint, currency: string, decimal: '.' | ','): string {
	const text = amountInput(minor, currency);
	return decimal === ',' ? text.replace('.', ',') : text;
}

/** A placeholder for an amount field in this currency and decimal separator ("0.00", "0,00", "0", "0.000"). */
export function amountPlaceholder(currency: string, decimal: '.' | ',' = '.'): string {
	return amountText(0n, currency, decimal);
}

/**
 * Normalises a typed exchange rate ("1,25" becomes "1.25") to the API's format, or null when it is not a positive
 * decimal number.
 */
export function parseRate(input: string): string | null {
	const text = input.trim().replace(',', '.');
	if (text.length > 30 || !/^[0-9]+(\.[0-9]+)?$/.test(text) || !/[1-9]/.test(text)) return null;
	return text;
}
