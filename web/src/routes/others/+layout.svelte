<script lang="ts">
	import type { Snippet } from 'svelte';
	import OthersTabs from '#lib/others/OthersTabs.svelte';

	let { children }: { children: Snippet } = $props();
</script>

<div class="space-y-3">
	<OthersTabs />
	{@render children()}
</div>
