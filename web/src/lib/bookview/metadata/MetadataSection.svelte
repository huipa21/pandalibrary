<script lang="ts">
	import type { Snippet } from 'svelte';
	import SectionCard from '#lib/ui/SectionCard.svelte';

	let { id, title, actions, children }: {
		id: string;
		title: string;
		actions?: Snippet;
		children: Snippet;
	} = $props();
</script>

<SectionCard {id} {title} {actions} padding="md">
	<div class="mt-3">{@render children()}</div>
</SectionCard>
