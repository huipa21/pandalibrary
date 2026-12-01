<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import { NOTE_COLORS, NOTE_HEX, noteBackground, noteColor } from './annotations.js';

	let { initial, color = 'yellow', disabled = false, onsave, oncancel, onchange, oncolor, ondelete }: {
		initial: string;
		color?: string;
		disabled?: boolean;
		onsave: (body: string) => void;
		oncancel: (body: string) => void;
		onchange?: (body: string) => void;
		oncolor?: (color: (typeof NOTE_COLORS)[number]) => void;
		ondelete?: () => void;
	} = $props();
	// svelte-ignore state_referenced_locally
	let body = $state(initial);
	let textarea: HTMLTextAreaElement;
	let root: HTMLDivElement;
	const current = $derived(noteColor(color));
	const background = $derived(noteBackground(color));
	const colorLabels: Record<(typeof NOTE_COLORS)[number], () => string> = {
		yellow: () => m['rp3.yellow'](),
		green: () => m['rp3.green'](),
		blue: () => m['rp3.blue'](),
		pink: () => m['rp3.pink'](),
		orange: () => m['rp3.orange'](),
		purple: () => m['rp3.purple']()
	};

	onMount(() => textarea.focus({ preventScroll: true }));

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			if (!disabled) oncancel(body);
		} else if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
			event.preventDefault();
			event.stopPropagation();
			if (!disabled && body.trim()) onsave(body);
		} else if (event.key === 'Tab') {
			const next = nextTrappedFocus(focusableWithin(root), document.activeElement, event.shiftKey);
			if (next) { event.preventDefault(); next.focus(); }
		}
	}
</script>

<div
	bind:this={root}
	class="sticky-note"
	style:--note-bg={background}
	role="dialog"
	tabindex="-1"
	aria-label={initial ? m['pv8.edit_comment']() : m['pv8.add_comment']()}
	{onkeydown}
>
	<textarea
		bind:this={textarea}
		bind:value={body}
		aria-label={m['pv8.comment']()}
		readonly={disabled}
		oninput={(event) => onchange?.(event.currentTarget.value)}
	></textarea>
	<div class="sticky-note-colors" role="group" aria-label={m['reader.note.color']()}>
		{#each NOTE_COLORS as option (option)}
			<button
				type="button"
				class="swatch"
				class:selected={option === current}
				aria-pressed={option === current}
				aria-label={colorLabels[option]()}
				title={colorLabels[option]()}
				{disabled}
				onclick={() => oncolor?.(option)}
			>
				<span class="swatch-dot" style:background-color={NOTE_HEX[option]} aria-hidden="true"></span>
			</button>
		{/each}
	</div>
	<div class="sticky-note-actions">
		{#if ondelete}
			<button type="button" class="delete" {disabled} onclick={ondelete}>{m['reader.note.delete']()}</button>
		{/if}
		<button type="button" {disabled} onclick={() => oncancel(body)}>{m['reader.note.cancel']()}</button>
		<button type="button" class="save" disabled={disabled || !body.trim()} onclick={() => onsave(body)}>{m['reader.note.save']()}</button>
	</div>
</div>

<style>
	.sticky-note {
		--note-bg: #fff3af;
		box-sizing: border-box;
		width: min(22rem, calc(100vw - 32px));
		max-width: 100%;
		padding: 16px;
		border: 1px solid color-mix(in oklab, var(--note-bg) 55%, #6b5a1d);
		border-radius: 2px 2px 14px 2px;
		background: var(--note-bg);
		color: #493d1b;
		color: contrast-color(var(--note-bg));
		box-shadow: 0 8px 22px rgb(0 0 0 / 18%);
		font: 14px/1.5 ui-sans-serif, system-ui, sans-serif;
	}
	textarea {
		box-sizing: border-box;
		display: block;
		width: 100%;
		min-height: 9rem;
		max-height: 50vh;
		padding: 8px;
		resize: vertical;
		border: 1px solid transparent;
		border-radius: 2px;
		background: transparent;
		color: inherit;
		font: inherit;
	}
	textarea:focus-visible { outline: 2px solid currentColor; outline-offset: 1px; }
	.sticky-note-colors { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
	.swatch {
		display: grid;
		place-items: center;
		width: 28px;
		height: 28px;
		padding: 0;
		border: 1px solid color-mix(in oklab, currentColor 45%, transparent);
		border-radius: 999px;
		background: transparent;
		cursor: pointer;
	}
	.swatch-dot {
		width: 18px;
		height: 18px;
		border: 1px solid color-mix(in oklab, currentColor 35%, transparent);
		border-radius: 999px;
		/* A colour swatch conveys meaning only through colour, so keep it in forced colours mode. */
		forced-color-adjust: none;
	}
	.swatch.selected { outline: 2px solid currentColor; outline-offset: 1px; }
	.swatch:focus-visible { outline: 2px solid currentColor; outline-offset: 2px; }
	.sticky-note-actions { display: flex; align-items: center; justify-content: flex-end; gap: 8px; margin-top: 12px; }
	button { min-height: 32px; padding: 4px 12px; border: 1px solid currentColor; border-radius: 4px; background: transparent; color: inherit; font: inherit; cursor: pointer; }
	button.delete { margin-right: auto; }
	button.save { background: color-mix(in oklab, currentColor 88%, transparent); color: var(--note-bg); border-color: transparent; }
	button:focus-visible { outline: 2px solid currentColor; outline-offset: 2px; }
	button:disabled { opacity: 0.5; cursor: default; }
</style>
