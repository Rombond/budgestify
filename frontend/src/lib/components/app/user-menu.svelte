<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { setMode, userPrefersMode } from 'mode-watcher';
	import { toast } from 'svelte-sonner';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import { i18n, LOCALES, t } from '#lib/i18n/index.svelte.js';
	import { session, type User } from '#lib/session.svelte.js';
	import UserIcon from '@lucide/svelte/icons/user';
	import ShieldIcon from '@lucide/svelte/icons/shield';
	import LanguagesIcon from '@lucide/svelte/icons/languages';
	import SunMoonIcon from '@lucide/svelte/icons/sun-moon';
	import LogOutIcon from '@lucide/svelte/icons/log-out';

	let { user }: { user: User } = $props();

	const initials = $derived(
		user.displayName
			.split(/\s+/)
			.filter(Boolean)
			.slice(0, 2)
			.map((w) => [...w][0]!.toUpperCase())
			.join('') || '?'
	);
	const themes = ['light', 'dark', 'system'] as const;

	async function logout() {
		// on success logout() leaves the app; it only comes back when the server did not end the session
		if (!(await session.logout())) toast.error(t('error.logout'));
	}
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger
		class={buttonVariants({ variant: 'secondary', size: 'icon-lg' }) + ' rounded-full'}
		aria-label={t('shell.userMenu')}
	>
		<span class="text-xs font-semibold">{initials}</span>
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="end" class="w-56">
		<DropdownMenu.Label class="flex flex-col">
			<span class="font-medium text-foreground">{user.displayName}</span>
			<span class="text-xs font-normal text-muted-foreground">{user.login}</span>
		</DropdownMenu.Label>
		<DropdownMenu.Separator />
		<DropdownMenu.Item onSelect={() => goto(resolve('/(app)/profile'))}>
			<UserIcon />{t('shell.profile')}
		</DropdownMenu.Item>
		<DropdownMenu.Item onSelect={() => goto(resolve('/(app)/settings/security'))}>
			<ShieldIcon />{t('shell.security')}
		</DropdownMenu.Item>
		<DropdownMenu.Sub>
			<DropdownMenu.SubTrigger><LanguagesIcon />{t('language.label')}</DropdownMenu.SubTrigger>
			<DropdownMenu.SubContent>
				<DropdownMenu.RadioGroup value={i18n.locale} onValueChange={(v) => i18n.set(v)}>
					{#each LOCALES as l (l.code)}
						<DropdownMenu.RadioItem value={l.code}>{l.name}</DropdownMenu.RadioItem>
					{/each}
				</DropdownMenu.RadioGroup>
			</DropdownMenu.SubContent>
		</DropdownMenu.Sub>
		<DropdownMenu.Sub>
			<DropdownMenu.SubTrigger><SunMoonIcon />{t('shell.theme')}</DropdownMenu.SubTrigger>
			<DropdownMenu.SubContent>
				<DropdownMenu.RadioGroup
					value={userPrefersMode.current}
					onValueChange={(v) => setMode(v as (typeof themes)[number])}
				>
					{#each themes as m (m)}
						<DropdownMenu.RadioItem value={m}>{t(`shell.theme.${m}`)}</DropdownMenu.RadioItem>
					{/each}
				</DropdownMenu.RadioGroup>
			</DropdownMenu.SubContent>
		</DropdownMenu.Sub>
		<DropdownMenu.Separator />
		<DropdownMenu.Item onSelect={logout}>
			<LogOutIcon />{t('shell.logout')}
		</DropdownMenu.Item>
	</DropdownMenu.Content>
</DropdownMenu.Root>
