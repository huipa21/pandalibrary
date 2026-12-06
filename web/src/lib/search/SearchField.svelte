<script lang="ts">
	import { tick } from 'svelte';
	import type { HTMLInputAttributes } from 'svelte/elements';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, filterControlClass } from '#lib/catalog/filter-styles.js';

	let {
		value = $bindable(''),
		input = $bindable<HTMLInputElement | null>(null),
		label,
		class: className = 'flex-1',
		clearLabel = m['search.clear'](),
		disabled = false,
		onsearch,
		onclear,
		clear = false,
		...attributes
	}: Omit<HTMLInputAttributes, 'value' | 'type' | 'class'> & {
		value?: string;
		input?: HTMLInputElement | null;
		label: string;
		class?: string;
		clearLabel?: string;
		disabled?: boolean;
		/** Called on Enter; when omitted the surrounding form submits natively. */
		onsearch?: () => void;
		/** Clears the field; the trailing X inside the field appears while `clear` is true. */
		onclear?: () => unknown;
		clear?: boolean;
	} = $props();

	const clearing = $derived(clear && Boolean(onclear) && value !== '');

	async function runClear() {
		value = '';
		await onclear?.();
		await tick();
		input?.focus({ preventScroll: true });
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key !== 'Enter' || !onsearch) return;
		event.preventDefault();
		onsearch();
	}
</script>

<div class="search-field {className}">
	<span class="search-field-glyph" aria-hidden="true">
		<Icon name="search" class={controlIconClass} />
	</span>
	<input
		{...attributes}
		type="search"
		aria-label={label}
		class="{filterControlClass} w-full min-w-0"
		autocomplete="off"
		bind:value
		bind:this={input}
		{disabled}
		{onkeydown}
	/>
	{#if clearing}
		<button type="button" class="search-field-clear" aria-label={clearLabel} title={clearLabel} onclick={runClear}>
			<Icon name="x" class="size-4" />
		</button>
	{/if}
</div>

<style>
	input::-webkit-search-cancel-button {
		-webkit-appearance: none;
		appearance: none;
		display: none;
	}
</style>
