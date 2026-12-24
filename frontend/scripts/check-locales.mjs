// Checks the shared locales against English (the source) and languages.json. Fails on: a language folder not
// listed in languages.json or the reverse, a wrong language code, an unknown key, an empty text, invalid ICU
// MessageFormat, or arguments that differ from English. Missing translations are only counted; --missing lists them.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { parse, TYPE } from '@formatjs/icu-messageformat-parser';

const dir = new URL('../../locales/', import.meta.url);
// web.json: the web app, and the texts the mobile apps share with it. mobile.json: what only the mobile apps say.
const files = ['web.json', 'mobile.json'];
const read = (lang, file) => JSON.parse(readFileSync(new URL(`${lang}/${file}`, dir), 'utf8'));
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

const languages = JSON.parse(readFileSync(new URL('languages.json', dir), 'utf8'));
const listed = languages.map((l) => l.code);
/** Whether a tag is written the usual way: fr, pt-BR, zh-Hant. */
const canonical = (tag) => {
	try {
		return Intl.getCanonicalLocales(tag)[0] === tag;
	} catch {
		return false;
	}
};
for (const { code, name, tag } of languages) {
	if (!canonical(code)) fail(`languages.json: ${code} is not a language code such as fr or pt-BR`);
	if (!name) fail(`languages.json: ${code} has no name`);
	if (!canonical(tag) || (tag !== code && !tag.startsWith(`${code}-`)))
		fail(`languages.json: the tag of ${code} must be ${code} with a region, such as fr-FR`);
}
const folders = readdirSync(dir, { withFileTypes: true })
	.filter((d) => d.isDirectory())
	.map((d) => d.name);
for (const code of listed) {
	for (const file of files) {
		if (!existsSync(new URL(`${code}/${file}`, dir)))
			fail(`languages.json lists ${code} but locales/${code}/${file} is missing`);
	}
}
for (const code of folders) {
	if (!listed.includes(code)) fail(`locales/${code} is not listed in languages.json`);
}

for (const file of files) {
	const en = read('en', file);
	for (const [key, text] of Object.entries(en)) {
		if (args(text) === null) fail(`en: ${key} is not valid ICU MessageFormat`);
	}
	for (const lang of folders.filter(
		(f) => f !== 'en' && listed.includes(f) && existsSync(new URL(`${f}/${file}`, dir))
	)) {
		const msgs = read(lang, file);
		for (const [key, text] of Object.entries(msgs)) {
			if (!(key in en)) fail(`${lang}: unknown key ${key}`);
			else if (!text.trim()) fail(`${lang}: ${key} is empty, leave it out to show English`);
			else if (args(text) === null) fail(`${lang}: ${key} is not valid ICU MessageFormat`);
			else if (args(text) !== args(en[key])) fail(`${lang}: ${key} arguments differ from English`);
		}
		const missing = Object.keys(en).filter((k) => !(k in msgs));
		if (missing.length) {
			console.log(
				`${lang}: ${missing.length} of ${Object.keys(en).length} not translated in ${file}`
			);
			if (process.argv.includes('--missing'))
				for (const key of missing)
					console.log(`  ${JSON.stringify(key)}: ${JSON.stringify(en[key])},`);
		}
	}
}
process.exit(failed ? 1 : 0);
