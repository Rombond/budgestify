// Checks the shared locales against English (the source) and languages.json. Fails on: a language folder not
// listed in languages.json or the reverse, an unknown key, invalid ICU MessageFormat, or arguments that differ
// from English. Missing translations are only listed.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { parse, TYPE } from '@formatjs/icu-messageformat-parser';

const dir = new URL('../../locales/', import.meta.url);
const read = (lang) => JSON.parse(readFileSync(new URL(`${lang}/web.json`, dir), 'utf8'));
let failed = false;
const fail = (msg) => {
	console.error(msg);
	failed = true;
};

/** The sorted argument names used by an ICU message ("count,name"), or null when it does not parse. */
function args(message) {
	const names = new Set();
	const walk = (nodes) => {
		for (const n of nodes) {
			if (n.type !== TYPE.literal && n.type !== TYPE.pound && n.value) names.add(n.value);
			if (n.options) for (const o of Object.values(n.options)) walk(o.value);
			if (n.children) walk(n.children);
		}
	};
	try {
		walk(parse(message));
	} catch {
		return null;
	}
	return [...names].sort().join(',');
}

const listed = JSON.parse(readFileSync(new URL('languages.json', dir), 'utf8')).map((l) => l.code);
const folders = readdirSync(dir, { withFileTypes: true })
	.filter((d) => d.isDirectory())
	.map((d) => d.name);
for (const code of listed) {
	if (!existsSync(new URL(`${code}/web.json`, dir)))
		fail(`languages.json lists ${code} but locales/${code}/web.json is missing`);
}
for (const code of folders) {
	if (!listed.includes(code)) fail(`locales/${code} is not listed in languages.json`);
}

const en = read('en');
for (const [key, text] of Object.entries(en)) {
	if (args(text) === null) fail(`en: ${key} is not valid ICU MessageFormat`);
}
for (const lang of folders.filter((f) => f !== 'en' && listed.includes(f))) {
	const msgs = read(lang);
	for (const [key, text] of Object.entries(msgs)) {
		if (!(key in en)) fail(`${lang}: unknown key ${key}`);
		else if (args(text) === null) fail(`${lang}: ${key} is not valid ICU MessageFormat`);
		else if (args(text) !== args(en[key])) fail(`${lang}: ${key} arguments differ from English`);
	}
	const missing = Object.keys(en).filter((k) => !(k in msgs));
	if (missing.length) console.log(`${lang}: ${missing.length} missing: ${missing.join(', ')}`);
}
process.exit(failed ? 1 : 0);
