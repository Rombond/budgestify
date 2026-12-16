import { expect, it } from 'vitest';
import { changed } from './changed.js';

it('sends a field only when it changed, and an empty one to clear it', () => {
	expect(changed(undefined, '')).toBeUndefined();
	expect(changed('bob', 'bob')).toBeUndefined();
	expect(changed(undefined, 'bob')).toBe('bob');
	expect(changed('bob', 'ann')).toBe('ann');
	expect(changed('bob', '')).toBe('');
});
