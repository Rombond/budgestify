import { expect, test } from 'vitest';
import { tokenOf, withToken } from './link-token.js';

test('the token of a link is never in what the browser sends', () => {
	const url = new URL(withToken('https://budget.example.com/register', 'invite', 'a+b/c=&d'));
	expect(url.pathname + url.search).toBe('/register');
	expect(tokenOf(url, 'invite')).toBe('a+b/c=&d');
});

test('a link of an older version still works', () => {
	expect(tokenOf(new URL('https://x.example/register?invite=abc'), 'invite')).toBe('abc');
	expect(tokenOf(new URL('https://x.example/reset-password?token=a%2Bb'), 'token')).toBe('a+b');
	expect(tokenOf(new URL('https://x.example/register'), 'invite')).toBe('');
});
