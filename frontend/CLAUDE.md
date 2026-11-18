# Frontend

SvelteKit SPA (adapter-static, `ssr = false`) embedded in and served by the Go binary. Svelte 5 runes, Tailwind 4, shadcn-svelte (bits-ui), openapi-fetch.

- Imports use the `#lib/...` alias with explicit extensions (`#lib/api/client.js`, `#lib/components/ui/card/index.js`).
- For any `.svelte` / `.svelte.ts` change run the Svelte MCP `svelte-autofixer` until clean.
- API types come from `src/lib/api/schema.d.ts`, generated from `../api/openapi.yaml` by `make generate`. Never hand-edit. Call the API only through `api` in `#lib/api/client.js` (same origin; Vite proxies `/api` in dev).
- Every user-facing string goes through `t('key')` (`#lib/i18n/index.svelte.js`). Add the key to `../locales/en/web.json` first, then `fr`. French: tutoiement, non-breaking space before `:` `;` `?` `!`. Messages are ICU MessageFormat (`{name}`, `{count, plural, one {# item} other {# items}}`). New language = new folder + one line in `../locales/languages.json`. Money and dates go through `formatMoney(minor, currency)` / `formatDate` in `#lib/i18n/format.js`.
- PWA: `static/manifest.webmanifest` + `src/service-worker/`. The service worker caches the app shell only: never cache `/api`, never queue writes offline.
- Money is displayed from integer minor units (ADR 0001); never parse amounts into floats for arithmetic.
- Checks: `npm run check`, `npm run check:i18n`, `npm run lint`, `npm run build`.
