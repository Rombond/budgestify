// Tiny typed i18n runtime. Catalogs are the JSON files in `locales/<code>/web.json` at the repository root;
// `locales/languages.json` lists the languages. English defines the keys; another language may leave a key
// out and English is shown instead.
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
		LOCALES.find((l) => l.code === c || l.tag.toLowerCase() === c)?.code ??
		LOCALES.find((l) => l.code === c.slice(0, 2))?.code ??
		null
	);
}

class I18n {
	locale = $state<Locale>('en');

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

/** The message for key in the current language, with {name} placeholders filled from params. */
export function t(key: Key, params: Record<string, string | number> = {}): string {
	const msg = catalogs[i18n.locale]?.[key] ?? en[key];
	return msg.replace(/\{(\w+)\}/g, (m, name: string) =>
		name in params ? String(params[name]) : m
	);
}
