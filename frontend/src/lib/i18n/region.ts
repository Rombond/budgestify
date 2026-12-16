// The currency a region mostly uses, to propose one in a form. Only a starting value: the User picks.
const EURO =
	'AT BE BG HR CY EE FI FR DE GR IE IT LV LT LU MT NL PT SK SI ES MC AD SM VA ME XK GP MQ GF RE YT'.split(
		' '
	);
const CURRENCIES: Record<string, string> = {
	CA: 'CAD',
	US: 'USD',
	GB: 'GBP',
	CH: 'CHF',
	AU: 'AUD',
	NZ: 'NZD',
	JP: 'JPY',
	SE: 'SEK',
	NO: 'NOK',
	DK: 'DKK',
	PL: 'PLN',
	CZ: 'CZK',
	IN: 'INR',
	BR: 'BRL',
	MX: 'MXN',
	MA: 'MAD',
	TN: 'TND',
	SN: 'XOF',
	CI: 'XOF'
};

/** The currency of the region of a BCP 47 tag, or an empty string when unknown. */
export function regionCurrency(tag: string): string {
	const region = new Intl.Locale(tag).region ?? '';
	return EURO.includes(region) ? 'EUR' : (CURRENCIES[region] ?? '');
}
