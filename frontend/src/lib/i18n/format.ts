// Locale-aware formatting on Intl, in the current language (i18n.tag).
import { i18n } from './index.svelte.js';

/**
 * Formats a money amount given, as everywhere in Budgestify (ADR 0001), as an integer in the currency's minor
 * unit plus its ISO 4217 code. The amount is turned into an exact decimal string, never a float, so no rounding
 * happens here. The number of minor digits (0 for JPY, 2 for EUR, 3 for BHD) comes from Intl.
 */
export function formatMoney(minor: bigint | number, currency: string): string {
	if (typeof minor === 'number' && !Number.isSafeInteger(minor)) {
		throw new RangeError(`money must be an integer number of minor units, got ${minor}`);
	}
	const nf = new Intl.NumberFormat(i18n.tag, { style: 'currency', currency });
	const digits = nf.resolvedOptions().maximumFractionDigits ?? 2;
	const n = BigInt(minor);
	const abs = (n < 0n ? -n : n).toString().padStart(digits + 1, '0');
	const decimal =
		(n < 0n ? '-' : '') + (digits === 0 ? abs : `${abs.slice(0, -digits)}.${abs.slice(-digits)}`);
	// Intl formats a decimal string exactly (Intl.NumberFormat v3)
	return nf.format(decimal as `${number}`);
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
