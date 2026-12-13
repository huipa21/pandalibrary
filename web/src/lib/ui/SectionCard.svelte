<script lang="ts">
	import type { Snippet } from 'svelte';
	import { sectionHeadingClass } from './section.js';

	let { id, title, description, actions, padding = 'lg', class: className = '', children }: {
		id: string;
		title: string;
		description?: string;
		actions?: Snippet;
		padding?: 'none' | 'sm' | 'md' | 'lg';
		class?: string;
		children: Snippet;
	} = $props();

	const paddingClass: Record<NonNullable<typeof padding>, string> = {
		none: '',
		sm: 'p-3',
		md: 'p-4',
		lg: 'p-5 sm:p-6'
	};
</script>

<section class={`card min-w-0 ${paddingClass[padding]} ${className}`} aria-labelledby={id}>
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div class="min-w-0">
			<h2 id={id} class={`rounded ${sectionHeadingClass} focus-visible:outline-2 focus-visible:outline-emerald-700`}>{title}</h2>
			{#if description}<p class="mt-1 text-sm text-slate-600">{description}</p>{/if}
		</div>
		{#if actions}{@render actions()}{/if}
	</div>
	{@render children()}
</section>
