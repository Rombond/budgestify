// The Operation form: what the User typed becomes an OperationInput, or the key of the message to show.
import type { components } from '#lib/api/schema.js';
import { amountText, knownCurrency, parseAmount, toMoney } from '#lib/ledger/money.js';
import { localeDecimal, operationFields, parseDecimal, type OperationKind } from './format.js';

export type Operation = components['schemas']['Operation'];
export type OperationInput = components['schemas']['OperationInput'];
export type Security = components['schemas']['Security'];

export type OperationForm = {
	kind: OperationKind;
	date: string;
	securityId: string;
	quantity: string;
	price: string;
	amount: string;
	fees: string;
};

export const emptyForm = (date: string): OperationForm => ({
	kind: 'buy',
	date,
	securityId: '',
	quantity: '',
	price: '',
	amount: '',
	fees: ''
});

export type ErrorKey =
	| 'invest.error.date'
	| 'invest.error.security'
	| 'invest.error.quantity'
	| 'invest.error.price'
	| 'invest.error.amount'
	| 'invest.error.fees';

/**
 * The input for the API. `currency` is the Security's (or the Account's without one). A buy or sale never sends an
 * amount, a split only a ratio.
 */
export function buildOperation(
	form: OperationForm,
	currency: string,
	decimal: '.' | ',',
	today: string
): { ok: true; input: OperationInput } | { ok: false; error: ErrorKey } {
	const f = operationFields(form.kind);
	if (!/^\d{4}-\d{2}-\d{2}$/.test(form.date) || form.date > today)
		return { ok: false, error: 'invest.error.date' };
	const input: OperationInput = { kind: form.kind, date: form.date };
	if (f.security) {
		if (!form.securityId) return { ok: false, error: 'invest.error.security' };
		input.securityId = form.securityId;
	}
	if (f.quantity) {
		const q = parseDecimal(form.quantity, decimal);
		if (!q) return { ok: false, error: 'invest.error.quantity' };
		input.quantity = q;
	}
	if (f.price) {
		const p = parseDecimal(form.price, decimal);
		if (!p) return { ok: false, error: 'invest.error.price' };
		input.price = p;
	}
	if (f.amount) {
		const minor = knownCurrency(currency) ? parseAmount(form.amount, currency, decimal) : null;
		if (minor === null || minor <= 0n) return { ok: false, error: 'invest.error.amount' };
		input.amount = toMoney(minor, currency);
	}
	if (f.fees && form.fees.trim() !== '') {
		const minor = knownCurrency(currency) ? parseAmount(form.fees, currency, decimal) : null;
		if (minor === null || minor < 0n) return { ok: false, error: 'invest.error.fees' };
		input.fees = toMoney(minor, currency);
	}
	return { ok: true, input };
}

/** The form that edits an existing Operation. */
export function formOf(op: Operation, decimal: '.' | ','): OperationForm {
	const f = operationFields(op.kind);
	const dec = (v?: string) => localeDecimal(v, decimal);
	const feeMinor = BigInt(op.fees.minor);
	return {
		kind: op.kind,
		date: op.date,
		securityId: op.securityId ?? '',
		quantity: dec(op.quantity),
		price: dec(op.price),
		amount: f.amount ? amountText(BigInt(op.amount.minor), op.amount.currency, decimal) : '',
		fees: feeMinor > 0n ? amountText(feeMinor, op.fees.currency, decimal) : ''
	};
}
