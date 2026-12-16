// Tags typed as text: separated by commas, a leading # dropped, each once.

export function parseTags(text: string): string[] {
	const tags = text.split(',').map((t) => t.trim().replace(/^#/, '').trim());
	return [...new Set(tags.filter(Boolean))];
}

/** The text with one more tag at the end. */
export function addTag(text: string, tag: string): string {
	return [...parseTags(text), tag].join(', ');
}
