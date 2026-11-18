// Checks locales/<lang>/web.json against English (the source): fails on an unknown key or a changed
// placeholder, lists missing translations without failing.
import { readFileSync, readdirSync } from 'node:fs';

const dir = new URL('../../locales/', import.meta.url);
const read = (lang) => JSON.parse(readFileSync(new URL(`${lang}/web.json`, dir), 'utf8'));
const placeholders = (s) =>
	[...s.matchAll(/\{(\w+)\}/g)]
		.map((m) => m[1])
		.sort()
		.join(',');

const en = read('en');
let failed = false;
for (const lang of readdirSync(dir, { withFileTypes: true }).filter(
	(d) => d.isDirectory() && d.name !== 'en'
)) {
	const msgs = read(lang.name);
	for (const [key, text] of Object.entries(msgs)) {
		if (!(key in en)) {
			console.error(`${lang.name}: unknown key ${key}`);
			failed = true;
		} else if (placeholders(text) !== placeholders(en[key])) {
			console.error(`${lang.name}: ${key} placeholders differ from English`);
			failed = true;
		}
	}
	const missing = Object.keys(en).filter((k) => !(k in msgs));
	if (missing.length) console.log(`${lang.name}: ${missing.length} missing: ${missing.join(', ')}`);
}
process.exit(failed ? 1 : 0);
