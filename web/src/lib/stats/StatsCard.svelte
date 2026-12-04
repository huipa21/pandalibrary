<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		title: string;
		description?: string;
		children: Snippet;
		class?: string;
	}

	let { title, description, children, class: className = '' }: Props = $props();
</script>

<section class={`card stats-card ${className}`} aria-label={title}>
	<header>
		<h2>{title}</h2>
		{#if description}<p>{description}</p>{/if}
	</header>
	<div class="content">{@render children()}</div>
</section>

<style>
	.stats-card { min-width: 0; color: var(--shell-text); }
	header { padding: 1rem 1.25rem; border-bottom: 1px solid var(--shell-border); }
	h2 { margin: 0; font-size: 0.9375rem; font-weight: 600; color: var(--shell-text); }
	p { margin: 0.375rem 0 0; font-size: 0.8125rem; line-height: 1.5; color: var(--shell-muted); }
	.content { display: grid; gap: 1rem; align-content: start; min-width: 0; padding: 1.25rem; }
	@media (max-width: 480px) {
		header { padding: 0.875rem 1rem; }
		.content { padding: 1rem; }
	}
</style>
