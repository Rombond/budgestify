// Tiny typed i18n runtime. Catalogs are the JSON files in `locales/<code>/web.json` at the repository root;
// `locales/languages.json` lists the languages. Messages use ICU MessageFormat (`{name}`, `{count, plural, one {…}
// other {…}}`). English defines the keys; another language may leave a key out and English is shown instead.
import { IntlMessageFormat } from 'intl-messageformat';
import en from '../../../../locales/en/web.json';
import languageList from '../../../../locales/languages.json';

export type Key = keyof typeof en;
export type Locale = string;
type Catalog = Partial<Record<Key, string>>;

export const LOCALES: { code: Locale; name: string; tag: string }[] = languageList;

// every locales/<code>/web.json is bundled, so adding a language needs no code change
const files = import.meta.glob('../../../../locales/*/web.json', {
	eager: true,
	import: 'default'
}) as Record<string, Catalog>;
const catalogs: Record<Locale, Catalog> = {};
for (const [file, catalog] of Object.entries(files)) {
	catalogs[file.split('/').at(-2)!] = catalog;
}

const STORAGE_KEY = 'budgestify-lang';

/** The listed language for a code or tag such as fr or fr-CA, or null. */
export function supported(code: string | null | undefined): Locale | null {
	const c = (code ?? '').toLowerCase();
	if (!c) return null;
	return (
		LOCALES.find((l) => l.code.toLowerCase() === c || l.tag.toLowerCase() === c)?.code ??
		LOCALES.find((l) => l.code === c.split('-')[0])?.code ??
		null
	);
}

/** The first of the browser's tags for a language that names a region, else fallback. */
export function regionalTag(
	language: Locale,
	browser: readonly string[],
	fallback: string
): string {
	const own = browser.find((b) =>
		new RegExp(`^${language}-([a-z]{4}-)?([a-z]{2}|\\d{3})$`, 'i').test(b)
	);
	return own ?? fallback;
}

class I18n {
	locale = $state<Locale>('en');

	/**
	 * BCP 47 tag of the current language, for Intl: with the browser's region for that language (fr-CA writes a
	 * Canadian dollar "$"), else the language's default (fr-FR).
	 */
	get tag(): string {
		const fallback = LOCALES.find((l) => l.code === this.locale)?.tag ?? 'en-US';
		return regionalTag(this.locale, navigator.languages ?? [], fallback);
	}

	/** Saved choice, then the browser languages, then English. */
	init() {
		let saved: string | null = null;
		try {
			saved = localStorage.getItem(STORAGE_KEY);
		} catch {
			/* private mode */
		}
		const browser = navigator.languages?.map(supported).find(Boolean);
		this.apply(supported(saved) ?? browser ?? 'en');
	}

	/** Switch language and remember the choice. */
	set(code: Locale) {
		this.apply(code);
		try {
			localStorage.setItem(STORAGE_KEY, this.locale);
		} catch {
			/* private mode */
		}
	}

	private apply(code: Locale) {
		this.locale = supported(code) ?? 'en';
		document.documentElement.lang = this.locale;
	}
}

export const i18n = new I18n();

// parsed messages, per language and key (a plain cache, not reactive state)
// eslint-disable-next-line svelte/prefer-svelte-reactivity
const compiled = new Map<string, IntlMessageFormat>();

/** The message for key in the current language, formatted with params (ICU MessageFormat). */
export function t(key: Key, params: Record<string, string | number> = {}): string {
	const own = catalogs[i18n.locale]?.[key];
	const locale = own === undefined ? 'en' : i18n.locale;
	const id = `${locale}\u0000${key}`;
	let fmt = compiled.get(id);
	if (!fmt) {
		fmt = new IntlMessageFormat(own ?? en[key], locale === 'en' ? 'en-US' : i18n.tag);
		compiled.set(id, fmt);
	}
	return String(fmt.format(params));
}

/** The document title for a page: "{page} · Budgestify". */
export function pageTitle(page: string): string {
	return t('app.pageTitle', { page });
}
