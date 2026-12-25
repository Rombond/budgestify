// Locale-aware formatting on Intl, in the current language (i18n.tag).
import { amountInput, minorDigits } from '#lib/ledger/money.js';
import { i18n } from './index.svelte.js';

/**
 * Formats a money amount given, as everywhere in Budgestify (ADR 0001), as an integer in the currency's minor
 * unit plus its ISO 4217 code. The amount is turned into an exact decimal string, never a float, so no rounding
 * happens here. The number of minor digits comes from the server's ISO 4217 table (#lib/ledger/money.js), not
 * from Intl, whose CLDR data differs for some currencies (HUF, IQD…).
 */
export function formatMoney(minor: bigint | number, currency: string): string {
	if (typeof minor === 'number' && !Number.isSafeInteger(minor)) {
		throw new RangeError(`money must be an integer number of minor units, got ${minor}`);
	}
	const digits = minorDigits(currency) ?? 2;
	const nf = new Intl.NumberFormat(i18n.tag, {
		style: 'currency',
		currency,
		minimumFractionDigits: digits,
		maximumFractionDigits: digits
	});
	// Intl formats a decimal string exactly (Intl.NumberFormat v3)
	return nf.format(amountInput(BigInt(minor), currency) as `${number}`);
}

/** The decimal separator of the current language ("." or ","). */
export function decimalSeparator(): '.' | ',' {
	const part = new Intl.NumberFormat(i18n.tag).formatToParts(1.5).find((p) => p.type === 'decimal');
	return part?.value === ',' ? ',' : '.';
}

/** Formats a date (Date, or an ISO string) in the current language. */
export function formatDate(
	date: Date | string,
	options: Intl.DateTimeFormatOptions = { dateStyle: 'medium' }
): string {
	return new Intl.DateTimeFormat(i18n.tag, options).format(
		typeof date === 'string' ? new Date(date) : date
	);
}

/** Formats a ratio (0.256 is "25.6 %" in French, "25.6%" in English) with at most one decimal. */
export function formatPercent(ratio: number): string {
	return new Intl.NumberFormat(i18n.tag, { style: 'percent', maximumFractionDigits: 1 }).format(
		ratio
	);
}

/** Joins words as the current language does ("a, b and c"). */
export function formatList(items: string[]): string {
	return new Intl.ListFormat(i18n.tag, { type: 'conjunction' }).format(items);
}
