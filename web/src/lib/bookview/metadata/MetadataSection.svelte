<script lang="ts">
	import type { Snippet } from 'svelte';

	let { id, title, actions, children }: {
		id: string;
		title: string;
		actions?: Snippet;
		children: Snippet;
	} = $props();
</script>

<section class="card min-w-0 space-y-4 p-5 sm:p-6" aria-labelledby={id}>
	<div class="flex flex-wrap items-center justify-between gap-2">
		<h2 id={id} class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{title}</h2>
		{#if actions}{@render actions()}{/if}
	</div>
	{@render children()}
</section>
