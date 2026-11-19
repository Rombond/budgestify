<script lang="ts">
	import RegisterForm from '#lib/components/app/register-form.svelte';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
</script>

<svelte:head>
	<title>{pageTitle(t('auth.setup.pageTitle'))}</title>
</svelte:head>

<header class="space-y-2">
	<h1 class="text-3xl font-semibold tracking-tight">{t('auth.setup.title')}</h1>
	<p class="text-muted-foreground">{t('auth.setup.subtitle')}</p>
</header>

<RegisterForm submitLabel={t('auth.setup.submit')} />
