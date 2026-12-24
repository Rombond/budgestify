// The auth screens are for visitors: a logged-in User goes to Home. /login and /setup also send each other the
// visitor who belongs on the other one, depending on whether the server has a User yet.
import { redirect } from '@sveltejs/kit';
import { resolve } from '$app/paths';
import { session } from '#lib/session.svelte.js';
import type { LayoutLoad } from './$types';

export const load: LayoutLoad = async ({ route }) => {
	const [user, providers] = await Promise.all([session.loadUser(), session.loadProviders()]);
	// a native app's login says nothing of who is logged in here
	if (route.id === '/(auth)/app-login') return { providers };
	if (user) redirect(307, resolve('/(app)'));
	if (route.id === '/(auth)/login' && providers.setupRequired)
		redirect(307, resolve('/(auth)/setup'));
	if (route.id === '/(auth)/setup' && !providers.setupRequired)
		redirect(307, resolve('/(auth)/login'));
	return { providers };
};
