// The time zone civil dates are read in: the picked Household's, else the browser's.
let zone: string | undefined;

/** Sets the zone of `todayIn` and `monthOf` (undefined: the browser's). An unknown one is ignored. */
export function setZone(name: string | undefined): void {
	zone = name && validZone(name) ? name : undefined;
}

export function validZone(name: string): boolean {
	try {
		new Intl.DateTimeFormat('en', { timeZone: name });
		return true;
	} catch {
		return false;
	}
}

/** The browser's IANA zone. */
export function browserZone(): string {
	return new Intl.DateTimeFormat().resolvedOptions().timeZone;
}

/** Every zone the browser knows, `current` included even when it does not list it. */
export function allZones(current: string): string[] {
	return [...new Set([...Intl.supportedValuesOf('timeZone'), current])].sort();
}

/** The civil date of an instant (now by default), YYYY-MM-DD. */
export function civilDate(at: Date = new Date(), timeZone: string | undefined = zone): string {
	const parts = new Intl.DateTimeFormat('en', {
		timeZone,
		calendar: 'gregory',
		numberingSystem: 'latn',
		year: 'numeric',
		month: '2-digit',
		day: '2-digit'
	}).formatToParts(at);
	const get = (type: string) => parts.find((p) => p.type === type)!.value;
	return `${get('year')}-${get('month')}-${get('day')}`;
}
