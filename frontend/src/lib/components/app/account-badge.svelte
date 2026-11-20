<script lang="ts">
	import { accountIcon, onColor } from '#lib/ledger/account-icons.js';

	/** A small coloured icon, with the Account's name unless `iconOnly`. */
	let {
		account,
		iconOnly = false,
		size = 'sm'
	}: {
		account: { name: string; color: string; icon: string };
		iconOnly?: boolean;
		size?: 'sm' | 'md';
	} = $props();

	const Icon = $derived(accountIcon(account.icon));
</script>

<span class="inline-flex min-w-0 items-center gap-1.5 align-middle">
	<span
		class={[
			'inline-flex shrink-0 items-center justify-center rounded-full',
			size === 'md' ? 'size-9' : 'size-4'
		]}
		style:background-color={account.color}
		style:color={onColor(account.color)}
		aria-hidden="true"
	>
		<Icon class={size === 'md' ? 'size-5' : 'size-2.5'} />
	</span>
	{#if iconOnly}
		<span class="sr-only">{account.name}</span>
	{:else}
		<span class="truncate">{account.name}</span>
	{/if}
</span>
