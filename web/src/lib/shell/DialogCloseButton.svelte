<script lang="ts">
	import Icon from '#lib/bookview/Icon.svelte';

	interface Props {
		/** Accessible name, from a Paraglide message. */
		label: string;
		onclick: () => void;
		disabled?: boolean;
		title?: string;
		class?: string;
		/** data-testid override; defaults to `dialog-close`. */
		testid?: string;
		buttonElement?: HTMLButtonElement | null;
	}

	let {
		label,
		onclick,
		disabled = false,
		title,
		class: className = '',
		testid = 'dialog-close',
		buttonElement = $bindable(null)
	}: Props = $props();
</script>

<button
	bind:this={buttonElement}
	type="button"
	data-testid={testid}
	class={`grid size-8 shrink-0 place-items-center rounded-md text-slate-500 hover:bg-slate-100 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600 disabled:opacity-60 disabled:hover:bg-transparent ${className}`}
	aria-label={label}
	title={title}
	{disabled}
	{onclick}
>
	<Icon name="x" class="size-5" />
</button>
