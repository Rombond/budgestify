import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, it } from 'vitest';

// Writes no screen calls, each with its reason. A new one is either given a screen or added here on purpose.
const withoutScreen = [
	'POST /auth/app/login', // these three: a native app's sign-in
	'POST /auth/app/register',
	'POST /auth/app/oidc',
	'POST /notifications/devices' // registers a phone: for the native apps
];

it('every write of the API has a screen, or is known not to', () => {
	const spec = readFileSync('../api/openapi.yaml', 'utf8');
	const paths = spec.slice(spec.indexOf('\npaths:'), spec.indexOf('\ncomponents:'));
	const source = readdirSync('src', { recursive: true, encoding: 'utf8' })
		.filter((f) => /\.(ts|svelte)$/.test(f) && !/(\.test|schema\.d)\.ts$/.test(f))
		.map((f) => readFileSync(join('src', f), 'utf8'))
		.join('\n');
	const calls = new Set(
		[...source.matchAll(/\.(POST|PUT|PATCH|DELETE)\(\s*'([^']+)'/g)].map((m) => `${m[1]} ${m[2]}`)
	);
	const writes: string[] = [];
	let path = '';
	for (const line of paths.split('\n')) {
		path = /^ {2}'?(\/[^':]*)'?:/.exec(line)?.[1] ?? path;
		const method = /^ {4}(post|put|patch|delete):/.exec(line)?.[1];
		if (method) writes.push(`${method.toUpperCase()} ${path}`);
	}
	expect(writes.length).toBeGreaterThan(50);
	expect(writes.filter((w) => !calls.has(w))).toEqual(withoutScreen);
});
