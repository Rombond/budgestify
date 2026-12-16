import { expect, it } from 'vitest';
import { addTag, parseTags } from './tags.js';

it('reads tags and adds one', () => {
	expect(parseTags(' #reno, cuisine ,, reno')).toEqual(['reno', 'cuisine']);
	expect(addTag('reno,', 'cuisine')).toBe('reno, cuisine');
	expect(addTag('', 'cuisine')).toBe('cuisine');
});
