// Typed API client. Types come from schema.d.ts, generated from api/openapi.yaml by `make generate`.
import createClient from 'openapi-fetch';
import type { paths } from './schema.js';

// same origin: the Go binary serves the app, and Vite proxies /api in dev
export const api = createClient<paths>({ baseUrl: '' });
