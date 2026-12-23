<script lang="ts">
	import { resolve } from '$app/paths';
	import * as Card from '#lib/components/ui/card/index.js';
	import { pageTitle, t } from '#lib/i18n/index.svelte.js';
	import HueIcon from '#lib/components/app/hue-icon.svelte';
	import type { Hue } from '#lib/ledger/category-look.js';
	import { session } from '#lib/session.svelte.js';
	import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
	import UserIcon from '@lucide/svelte/icons/user';
	import ShieldIcon from '@lucide/svelte/icons/shield';
	import BellIcon from '@lucide/svelte/icons/bell';
	import UserCogIcon from '@lucide/svelte/icons/user-cog';
	import TicketIcon from '@lucide/svelte/icons/ticket';
	import UsersIcon from '@lucide/svelte/icons/users';
	import CalendarClockIcon from '@lucide/svelte/icons/calendar-clock';
	import LandmarkIcon from '@lucide/svelte/icons/landmark';
	import PiggyBankIcon from '@lucide/svelte/icons/piggy-bank';
	import FolderTreeIcon from '@lucide/svelte/icons/folder-tree';
	import TagsIcon from '@lucide/svelte/icons/tags';
	import ScaleIcon from '@lucide/svelte/icons/scale';
	import SplitIcon from '@lucide/svelte/icons/split';
	import TrendingUpIcon from '@lucide/svelte/icons/trending-up';
	import WalletIcon from '@lucide/svelte/icons/wallet';
	import GaugeIcon from '@lucide/svelte/icons/gauge';
	import ChartColumnIcon from '@lucide/svelte/icons/chart-column';
</script>

<svelte:head>
	<title>{pageTitle(t('nav.more'))}</title>
</svelte:head>

{#snippet row(href: string, icon: typeof UserIcon, label: string, hue: Hue)}
	<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- href is already resolved -->
	<a {href} class="flex items-center gap-3 px-5 py-3 transition-colors hover:bg-muted/60">
		<HueIcon {icon} {hue} size="sm" />
		<span class="flex-1 font-medium">{label}</span>
		<ChevronRightIcon class="size-4 text-muted-foreground" />
	</a>
{/snippet}

<h1 class="mb-6 text-3xl font-semibold tracking-tight">{t('nav.more')}</h1>

<div class="grid items-start gap-8 lg:grid-cols-2 xl:grid-cols-3">
	<section class="space-y-2">
		<Card.Root class="gap-0 divide-y overflow-hidden py-0">
			{@render row(
				resolve('/(app)/recurring/upcoming'),
				CalendarClockIcon,
				t('due.title'),
				'orange'
			)}
			{@render row(resolve('/(app)/budget'), PiggyBankIcon, t('page.more.budget'), 'green')}
			{@render row(resolve('/(app)/more/balances'), ScaleIcon, t('balances.title'), 'violet')}
			{@render row(resolve('/(app)/more/sharing'), SplitIcon, t('sharing.title'), 'pink')}
			{@render row(resolve('/(app)/more/portfolio'), TrendingUpIcon, t('portfolio.title'), 'blue')}
			{@render row(resolve('/(app)/more/net-worth'), WalletIcon, t('networth.title'), 'teal')}
			{@render row(resolve('/(app)/more/contribution-room'), GaugeIcon, t('room.title'), 'yellow')}
			{@render row(resolve('/(app)/more/reports'), ChartColumnIcon, t('reports.title'), 'red')}
		</Card.Root>
	</section>

	<section class="space-y-2">
		<h2 class="px-1 text-sm font-medium text-muted-foreground">{t('page.more.settings')}</h2>
		<Card.Root class="gap-0 divide-y overflow-hidden py-0">
			{@render row(resolve('/(app)/profile'), UserIcon, t('shell.profile'), 'slate')}
			{@render row(resolve('/(app)/settings/security'), ShieldIcon, t('shell.security'), 'slate')}
			{@render row(
				resolve('/(app)/settings/notifications'),
				BellIcon,
				t('shell.notifications'),
				'slate'
			)}
			{@render row(
				resolve('/(app)/settings/categories'),
				FolderTreeIcon,
				t('categories.title'),
				'slate'
			)}
			{@render row(resolve('/(app)/settings/rules'), TagsIcon, t('nav.rules'), 'slate')}
			{@render row(resolve('/(app)/settings/connections'), LandmarkIcon, t('bank.title'), 'slate')}
			{@render row(resolve('/(app)/more/households'), UsersIcon, t('households.title'), 'slate')}
		</Card.Root>
	</section>

	{#if session.user?.isAdmin}
		<section class="space-y-2">
			<h2 class="px-1 text-sm font-medium text-muted-foreground">{t('page.more.admin')}</h2>
			<Card.Root class="gap-0 divide-y overflow-hidden py-0">
				{@render row(resolve('/(app)/settings/users'), UserCogIcon, t('users.title'), 'slate')}
				{@render row(
					resolve('/(app)/more/invitations'),
					TicketIcon,
					t('invitations.title'),
					'slate'
				)}
			</Card.Root>
		</section>
	{/if}
</div>
