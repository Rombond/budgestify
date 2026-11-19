// Route guard: every page of the app shell needs a session. Without one (401 on /me) the User goes to /login,
// or to /setup on a server that has no User yet. An unreachable server shows the error page (503).
import { redirect } from '@sveltejs/kit';
import { resolve } from '$app/paths';
import { session } from '#lib/session.svelte.js';
import type { LayoutLoad } from './$types';

export const load: LayoutLoad = async () => {
	const user = session.user ?? (await session.loadUser());
	if (!user) {
		const providers = await session.loadProviders();
		redirect(307, resolve(providers.setupRequired ? '/(auth)/setup' : '/(auth)/login'));
	}
	return { user };
};
