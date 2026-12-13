<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import SectionCard from '#lib/ui/SectionCard.svelte';
	import ExpandableText from '../ExpandableText.svelte';

	let { description }: { description: string | null } = $props();
</script>

<SectionCard id="book-overview-heading" title={m['bd7.overview']()} padding="lg">
	<div class="mt-3">
		{#if description}
			<div class="text-sm leading-6 text-slate-700"><ExpandableText text={description} lines={6} /></div>
		{:else}
			<p class="text-sm text-slate-500">{m['bd7.no_overview']()}</p>
		{/if}
	</div>
</SectionCard>
