<script lang="ts">
	import AccountBadge from '#lib/components/app/account-badge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import {
		ACCOUNT_COLORS,
		ACCOUNT_ICON_NAMES,
		ACCOUNT_ICONS,
		DEFAULT_APPEARANCE,
		onColor
	} from '#lib/ledger/account-icons.js';
	import type { components } from '#lib/api/schema.js';

	/** Colour and icon pickers of an Account; "" for either means the default of the type. */
	const uid = $props.id();

	let {
		color = $bindable(''),
		icon = $bindable(''),
		type,
		explicit = false
	}: {
		color: string;
		icon: string;
		type: components['schemas']['AccountType'];
		/** An existing Account always holds a colour and an icon: reset goes back to the type's, not to "". */
		explicit?: boolean;
	} = $props();

	const COLOR_HEXES: string[] = ACCOUNT_COLORS.map((c) => c.hex);

	/** Roving tabindex: only the checked radio (or the first, when none is) is a tab stop. */
	function tabbable(current: string, all: readonly string[], value: string): 0 | -1 {
		const active = all.includes(current) ? current : all[0];
		return value === active ? 0 : -1;
	}

	/** Arrow keys move the choice within a radio group and focus the new radio. */
	function roving(
		e: KeyboardEvent,
		all: readonly string[],
		current: string,
		pick: (v: string) => void
	) {
		const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
		if (!step) return;
		e.preventDefault();
		const at = Math.max(0, all.indexOf(current));
		pick(all[(at + step + all.length) % all.length]);
		const radios = (e.currentTarget as HTMLElement).parentElement?.querySelectorAll<HTMLElement>(
			'[role="radio"]'
		);
		radios?.[(at + step + all.length) % all.length]?.focus();
	}

	const shown = $derived({
		name: t(`accounts.type.${type}`),
		color: color || DEFAULT_APPEARANCE[type].color,
		icon: icon || DEFAULT_APPEARANCE[type].icon
	});
</script>

<fieldset class="grid gap-3">
	<legend class="mb-1 flex items-center gap-3 text-sm font-medium">
		<AccountBadge account={shown} iconOnly size="md" />
		{t('accounts.appearance')}
	</legend>
	<div class="grid gap-2">
		<Label id={`${uid}-color`}>{t('accounts.field.color')}</Label>
		<div
			class="flex flex-wrap items-center gap-2"
			role="radiogroup"
			aria-labelledby={`${uid}-color`}
		>
			{#each ACCOUNT_COLORS as c (c.hex)}
				<button
					type="button"
					role="radio"
					aria-checked={shown.color === c.hex}
					aria-label={t(`accounts.color.${c.name}`)}
					title={t(`accounts.color.${c.name}`)}
					tabindex={tabbable(shown.color, COLOR_HEXES, c.hex)}
					class={[
						'size-7 rounded-full border-2 transition-transform',
						shown.color === c.hex ? 'scale-110 border-foreground' : 'border-transparent'
					]}
					style:background-color={c.hex}
					style:color={onColor(c.hex)}
					onclick={() => (color = c.hex)}
					onkeydown={(e) => roving(e, COLOR_HEXES, shown.color, (v) => (color = v))}
				></button>
			{/each}
			<input
				type="color"
				class="size-7 cursor-pointer rounded-full border-0 bg-transparent p-0"
				aria-label={t('accounts.field.colorCustom')}
				value={shown.color}
				oninput={(e) => (color = e.currentTarget.value)}
			/>
		</div>
	</div>
	<div class="grid gap-2">
		<Label id={`${uid}-icon`}>{t('accounts.field.icon')}</Label>
		<div class="flex flex-wrap gap-1.5" role="radiogroup" aria-labelledby={`${uid}-icon`}>
			{#each ACCOUNT_ICON_NAMES as name (name)}
				{@const Icon = ACCOUNT_ICONS[name]}
				<button
					type="button"
					role="radio"
					aria-checked={shown.icon === name}
					aria-label={t(`accounts.icon.${name}`)}
					title={t(`accounts.icon.${name}`)}
					tabindex={tabbable(shown.icon, ACCOUNT_ICON_NAMES, name)}
					class={[
						'flex size-9 items-center justify-center rounded-lg border transition-colors',
						shown.icon === name
							? 'border-primary bg-primary/10 text-primary'
							: 'text-muted-foreground hover:bg-muted'
					]}
					onclick={() => (icon = name)}
					onkeydown={(e) => roving(e, ACCOUNT_ICON_NAMES, shown.icon, (v) => (icon = v))}
				>
					<Icon class="size-4" />
				</button>
			{/each}
		</div>
	</div>
	{#if explicit ? color !== DEFAULT_APPEARANCE[type].color || icon !== DEFAULT_APPEARANCE[type].icon : color || icon}
		<Button
			type="button"
			variant="ghost"
			size="sm"
			class="w-fit"
			onclick={() => {
				color = explicit ? DEFAULT_APPEARANCE[type].color : '';
				icon = explicit ? DEFAULT_APPEARANCE[type].icon : '';
			}}
		>
			{t('accounts.appearance.reset')}
		</Button>
	{/if}
</fieldset>
