// Checks the shared locales against English (the source) and languages.json. Fails on: a language folder not
// listed in languages.json or the reverse, a wrong language code, an unknown key, an empty text, invalid ICU
// MessageFormat, or arguments that differ from English. Missing translations are only counted: the apps show
// English for them.
//
// `npm run --silent check:i18n -- de` prints the texts German does not have yet, in English, ready to be translated;
// `-- --missing` those of every language.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { parse, TYPE } from '@formatjs/icu-messageformat-parser';

const dir = new URL('../../locales/', import.meta.url);
// web.json: the web app, and the native apps. app.json: the iOS app only, mobile.json: the Android app only; there they
// win over web.json.
const FILES = ['web.json', 'app.json', 'mobile.json'];
const read = (lang, file) => {
	const url = new URL(`${lang}/${file}`, dir);
	return existsSync(url) ? JSON.parse(readFileSync(url, 'utf8')) : {};
};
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

const missing = (lang, file) => {
	const msgs = read(lang, file);
	return Object.entries(read('en', file)).filter(([key]) => !(key in msgs));
};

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

const asked = process.argv.slice(2).find((arg) => !arg.startsWith('--'));
if (asked) {
	if (!listed.includes(asked)) {
		console.error(`${asked} is not listed in languages.json`);
		process.exit(1);
	}
	for (const file of FILES) {
		console.log(`locales/${asked}/${file}`);
		console.log(JSON.stringify(Object.fromEntries(missing(asked, file)), null, 2));
	}
	process.exit(0);
}

const folders = readdirSync(dir, { withFileTypes: true })
	.filter((d) => d.isDirectory())
	.map((d) => d.name);
for (const code of listed) {
	for (const file of FILES) {
		if (!existsSync(new URL(`${code}/${file}`, dir)))
			fail(`languages.json lists ${code} but locales/${code}/${file} is missing`);
	}
}
for (const code of folders) {
	if (!listed.includes(code)) fail(`locales/${code} is not listed in languages.json`);
}

for (const file of FILES) {
	const en = read('en', file);
	for (const [key, text] of Object.entries(en)) {
		if (args(text) === null) fail(`en/${file}: ${key} is not valid ICU MessageFormat`);
	}
	for (const lang of folders.filter((f) => f !== 'en' && listed.includes(f))) {
		for (const [key, text] of Object.entries(read(lang, file))) {
			if (!(key in en)) fail(`${lang}/${file}: unknown key ${key}`);
			else if (!text.trim()) fail(`${lang}/${file}: ${key} is empty, leave it out to show English`);
			else if (args(text) === null) fail(`${lang}/${file}: ${key} is not valid ICU MessageFormat`);
			else if (args(text) !== args(en[key]))
				fail(`${lang}/${file}: ${key} arguments differ from English`);
		}
		const left = missing(lang, file);
		if (left.length)
			console.log(`${lang}/${file}: ${left.length} of ${Object.keys(en).length} texts missing`);
		if (process.argv.includes('--missing'))
			for (const [key, text] of left)
				console.log(`  ${JSON.stringify(key)}: ${JSON.stringify(text)},`);
	}
}
process.exit(failed ? 1 : 0);
