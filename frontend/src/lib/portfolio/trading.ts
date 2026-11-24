// A Security quoted in another currency than it is held in (ADR 0019): a US share a broker reports in CAD. Its
// page reads in the trading currency, like the broker's and a charting site's; the held currency is a side note.
// Display only: the stored amounts stay exact in the held currency, these are conversions for reading.
import { minorDigits, minorOf, type Money } from '#lib/ledger/money.js';

type Priced = { price: string; tradingPrice?: string };

/** The trading currency's units per held unit on a Price (tradingPrice / price), undefined without a trading price. */
export function tradingRate(p: Priced | undefined): number | undefined {
	if (!p?.tradingPrice) return undefined;
	const held = Number(p.price);
	const traded = Number(p.tradingPrice);
	if (!(held > 0) || !(traded > 0)) return undefined;
	return traded / held;
}

/** The Prices in the trading currency: each point's tradingPrice, points without one dropped. */
export function tradingSeries<P extends Priced>(prices: P[]): P[] {
	return prices
		.filter((p) => !!p.tradingPrice)
		.map((p) => ({ ...p, price: p.tradingPrice as string }));
}

/** An amount of the held currency read in the trading currency at rate (rounded to the trading currency.s minor unit). */
export function inTrading(m: Money, rate: number, currency: string): Money {
	const from = minorDigits(m.currency) ?? 2;
	const to = minorDigits(currency) ?? 2;
	const major = (Number(minorOf(m)) / 10 ** from) * rate;
	return { minor: String(Math.round(major * 10 ** to)), currency };
}
