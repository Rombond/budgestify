<script lang="ts">
	import './layout.css';
	import { ModeWatcher } from 'mode-watcher';
	import { onMount } from 'svelte';
	import { Toaster } from '#lib/components/ui/sonner/index.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	i18n.init();
	onMount(() => session.watch());
</script>

<!-- the CSP allows no inline script: the theme is applied once the app runs -->
<ModeWatcher
	disableHeadScriptInjection
	defaultMode="dark"
	themeColors={{ dark: '#0d1210', light: '#f2f5f3' }}
/>
<Toaster
	position="top-center"
	containerAriaLabel={t('toast.notifications')}
	closeButtonAriaLabel={t('toast.close')}
/>
<a
	href="#main"
	class="sr-only z-50 rounded-lg bg-background px-4 py-2 font-medium shadow focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
>
	{t('app.skipToContent')}
</a>
{@render children()}
