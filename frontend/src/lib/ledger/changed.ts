/**
 * What to send for an optional field of a PUT where "omitted" means unchanged and "" clears: undefined when the choice
 * is what it was (a Member who may not change it must not be refused for it).
 */
export function changed(before: string | undefined, chosen: string): string | undefined {
	return (before ?? '') === chosen ? undefined : chosen;
}
