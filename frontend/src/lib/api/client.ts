// Typed API client. Types come from schema.d.ts, generated from api/openapi.yaml by `make generate`.
import createClient from 'openapi-fetch';
import type { paths } from './schema.js';

/**
 * The API's path (the spec's server URL). The Go binary serves it at the origin root, not under the web app's
 * base path, so it is not a SvelteKit route and does not go through resolve(). Vite proxies /api in dev.
 */
export const API_BASE = '/api/v1';

export const api = createClient<paths>({ baseUrl: API_BASE });
