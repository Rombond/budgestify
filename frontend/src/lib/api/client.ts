// Typed API client. Types come from schema.d.ts, generated from api/openapi.yaml by `make generate`.
import createClient from 'openapi-fetch';
import type { paths } from './schema.js';

// same origin under /api/v1 (the spec's server URL): the Go binary serves the app, Vite proxies /api in dev
export const api = createClient<paths>({ baseUrl: '/api/v1' });
