<script lang="ts">
	import * as Alert from '#lib/components/ui/alert/index.js';
	import CircleAlertIcon from '@lucide/svelte/icons/circle-alert';

	let { message }: { message: string } = $props();
</script>

<!-- Alert.Root has role="alert", which screen readers announce when it appears -->
{#if message}
	<Alert.Root variant="destructive">
		<CircleAlertIcon />
		<Alert.Description>{message}</Alert.Description>
	</Alert.Root>
{/if}
