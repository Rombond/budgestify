<script lang="ts">
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import AppLogo from '#lib/components/app/app-logo.svelte';
	import UserMenu from '#lib/components/app/user-menu.svelte';
	import { isActive, isItemActive, NAV, sidebarFor } from '#lib/components/app/nav.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { rebindDevice } from '#lib/push.js';
	import { households, PERSONAL } from '#lib/ledger/household.svelte.js';
	import { looks } from '#lib/ledger/looks.svelte.js';
	import { session } from '#lib/session.svelte.js';
	import type { LayoutProps } from './$types';

	let { data, children }: LayoutProps = $props();

	// the guard put the User in session; data.user covers the first render
	const user = $derived(session.user ?? data.user);
	const groups = $derived(sidebarFor(Boolean(user?.isAdmin)));
	// the Households are the logged-in User's: reload them whenever that User changes
	$effect(() => {
		if (user?.id) void households.load();
	});
	// the icons of every category they may meet
	$effect(() => {
		if (user?.id && households.loaded) {
			void households.list;
			void looks.load();
		}
	});
	// a device this User enabled push on follows them into their new session
	$effect(() => {
		if (user?.id) void rebindDevice(user.id, i18n.locale);
	});
</script>

<div class="min-h-svh bg-background md:flex">
	<aside class="sticky top-0 hidden h-svh w-60 shrink-0 flex-col gap-4 p-4 md:flex">
		<a href={resolve('/(app)')} class="flex items-center px-2 pt-1">
			<AppLogo />
		</a>
		<nav aria-label={t('nav.main')} class="-mx-1 flex flex-col gap-3 overflow-y-auto px-1 pb-2">
			{#each groups as group (group.label)}
				<div
					class="flex flex-col gap-0.5"
					role="group"
					aria-labelledby={`nav-group-${group.label}`}
				>
					<span
						id={`nav-group-${group.label}`}
						class="px-3 pb-1 text-xs font-semibold text-muted-foreground"
					>
						{t(group.label)}
					</span>
					{#each group.items as item (item.href)}
						{@const active = isItemActive(item, page.url.pathname)}
						<a
							href={resolve(item.route)}
							aria-current={active ? 'page' : undefined}
							class={[
								'flex items-center gap-3 rounded-lg px-3 py-1.5 text-sm font-medium transition-colors',
								active
									? 'bg-card font-semibold text-primary ring-1 ring-border'
									: 'text-foreground/85 hover:bg-card hover:text-foreground'
							]}
						>
							<item.icon class="size-4.5" />
							{t(item.label)}
						</a>
					{/each}
				</div>
			{/each}
		</nav>
	</aside>

	<div class="flex min-w-0 flex-1 flex-col">
		<header
			class="sticky top-0 z-30 flex items-center justify-between gap-3 bg-background/90 px-4 py-3 pt-[max(0.75rem,env(safe-area-inset-top))] backdrop-blur"
		>
			<Select.Root
				type="single"
				bind:value={() => households.selectedId, (id) => households.select(id)}
			>
				<Select.Trigger
					class="min-w-36 bg-card font-semibold dark:bg-card"
					aria-label={t('shell.household')}
				>
					{households.selected?.name ?? t('shell.personal')}
					{#if households.selected?.archived}
						<Badge variant="secondary" class="text-xs">{t('households.archived.title')}</Badge>
					{/if}
				</Select.Trigger>
				<Select.Content>
					<Select.Item value={PERSONAL} label={t('shell.personal')} />
					{#each households.list as h (h.id)}
						<Select.Item value={h.id} label={h.name} />
					{/each}
					{#if households.selected?.archived}
						<Select.Item value={households.selected.id} label={households.selected.name} />
					{/if}
				</Select.Content>
			</Select.Root>
			{#if user}
				<UserMenu {user} />
			{/if}
		</header>

		<main id="main" class="w-full flex-1 px-4 pt-3 pb-28 md:pb-10 lg:px-8">
			{@render children()}
		</main>
	</div>

	<nav
		aria-label={t('nav.main')}
		class="fixed inset-x-0 bottom-0 z-30 grid grid-cols-5 border-t bg-card/95 pb-[env(safe-area-inset-bottom)] backdrop-blur md:hidden"
	>
		{#each NAV as entry (entry.href)}
			{@const active = isActive(entry, page.url.pathname)}
			<a
				href={resolve(entry.route)}
				aria-current={active ? 'page' : undefined}
				class={[
					'flex flex-col items-center gap-1 py-2.5 text-[0.7rem] font-medium',
					active ? 'text-primary' : 'text-muted-foreground'
				]}
			>
				<entry.icon class="size-5" />
				{t(entry.label)}
			</a>
		{/each}
	</nav>
</div>
