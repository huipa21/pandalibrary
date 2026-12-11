<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { resolveMarkColor, type MarkColor, type HighlightStyle } from '../../annotations.js';
	import type { Highlight } from '../../types.js';
	import ColorPalette from './ColorPalette.svelte';
	import { roving } from './roving.js';
	import { floatAt } from './float-at.js';
	import type { RectLike } from './floating.js';
	import '../../toolbar/toolbar.css';

	let {
		anchor, bounds, hidden = false, mark = null, highlightColor, lineColor, disabled = false,
		oncopy, onlookup, onmark, onstyle, oncomment, onbookmark, ondelete, onpick, onescape, wordbook
	}: {
		anchor: RectLike;
		bounds: RectLike;
		hidden?: boolean;
		/** An existing mark: the toolbar then edits it as a dialog instead of marking a selection. */
		mark?: Highlight | null;
		highlightColor: MarkColor;
		lineColor: MarkColor;
		disabled?: boolean;
		oncopy: () => void;
		onlookup?: () => void;
		onmark?: (style: HighlightStyle) => void;
		onstyle?: (style: HighlightStyle) => void;
		oncomment: () => void;
		onbookmark?: () => void;
		ondelete?: () => void;
		onpick: (style: HighlightStyle, color: MarkColor) => void;
		onescape: () => void;
		wordbook?: Snippet;
	} = $props();

	const styles: { value: HighlightStyle; icon: 'highlighter' | 'underline' | 'strikethrough'; label: () => string }[] = [
		{ value: 'highlight', icon: 'highlighter', label: () => m['pv8.highlight']() },
		{ value: 'underline', icon: 'underline', label: () => m['pv8.underline']() },
		{ value: 'strikeout', icon: 'strikethrough', label: () => m['pv8.strikeout']() }
	];
	let paletteOpen = $state<HighlightStyle | null>(null);
	let styleGroup = $state<HTMLDivElement>();
	const current = $derived(mark ? mark.style ?? 'highlight' : null);
	const hasNote = $derived(!!(mark && (mark.body_md.trim() || mark.asset_sha256)));
	const paletteValue = $derived(paletteOpen === 'underline' ? lineColor : highlightColor);

	onMount(() => {
		if (!mark) return;
		styleGroup?.querySelector<HTMLElement>(`[data-mark-style="${current ?? 'highlight'}"]`)?.focus({ preventScroll: true });
	});

	function onkeydown(event: KeyboardEvent) {
		if (event.key !== 'Escape') return;
		event.preventDefault();
		event.stopPropagation();
		if (paletteOpen) {
			const style = paletteOpen;
			paletteOpen = null;
			styleGroup?.querySelector<HTMLElement>(`[data-mark-style="${style}"]`)?.focus();
		} else onescape();
	}

	/** A style click lands the mark (or converts it) and opens the colour panel of that ink. */
	function choose(style: HighlightStyle) {
		if (mark) onstyle?.(style);
		else onmark?.(style);
		paletteOpen = style === 'strikeout' ? null : style;
	}

	function onstylekey(event: KeyboardEvent) {
		const keys: Record<string, number> = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 };
		if (!(event.key in keys)) return;
		event.preventDefault();
		event.stopPropagation();
		const index = styles.findIndex((style) => style.value === (current ?? 'highlight'));
		const next = styles[(index + keys[event.key] + styles.length) % styles.length];
		choose(next.value);
		styleGroup?.querySelector<HTMLElement>(`[data-mark-style="${next.value}"]`)?.focus();
	}

	function fitPalette(node: HTMLElement, params: { anchor: RectLike; bounds: RectLike }) {
		const toolbar = node.parentElement;
		if (!toolbar) throw new Error('The mark palette has no toolbar.');
		let current = params;
		let frame = 0;
		const place = () => {
			const rect = toolbar.getBoundingClientRect();
			const top = Math.max(0, current.bounds.top) + 4;
			const bottom = Math.min(window.innerHeight, current.bounds.bottom) - 4;
			node.style.maxHeight = `${Math.max(0, bottom - top)}px`;
			const height = node.offsetHeight;
			const below = rect.bottom + 4;
			const above = rect.top - height - 4;
			const preferred = below + height <= bottom ? below : above >= top ? above : below;
			node.style.top = `${Math.max(top, Math.min(preferred, Math.max(top, bottom - height))) - rect.top}px`;
		};
		function schedule() {
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(place);
		}
		const observer = new ResizeObserver(schedule);
		observer.observe(node);
		observer.observe(toolbar);
		window.addEventListener('resize', schedule);
		schedule();
		return {
			update(next: typeof params) { current = next; schedule(); },
			destroy() {
				cancelAnimationFrame(frame);
				observer.disconnect();
				window.removeEventListener('resize', schedule);
			}
		};
	}

	// Buttons must not take the pointer focus away from the text, or the selection collapses.
	const keep = (event: MouseEvent) => event.preventDefault();
</script>

<div
	use:roving
	use:floatAt={{ anchor, bounds }}
	class="pv8-floating pv8-toolbar"
	class:pv8-hidden={hidden}
	role={mark ? 'dialog' : 'toolbar'}
	tabindex="-1"
	aria-label={mark ? m['pv8.mark_actions']() : m['pv8.selection_actions']()}
	data-testid={mark ? 'pv8-mark-toolbar' : 'pv8-selection-toolbar'}
	data-annotation-id={mark?.id}
	{onkeydown}
>
	<div bind:this={styleGroup} class="pv8-styles" role="radiogroup" aria-label={m['pv8.style']()} tabindex="-1" onkeydown={onstylekey}>
		{#each styles as style (style.value)}
			<button
				type="button"
				role="radio"
				class="pv4-button"
				data-roving
				data-mark-style={style.value}
				aria-checked={current === style.value}
				aria-label={style.label()}
				title={style.label()}
				{disabled}
				onmousedown={keep}
				onclick={() => choose(style.value)}
			>
				<Icon name={style.icon} />
			</button>
		{/each}
	</div>
	{#if onlookup}
		<button type="button" class="pv4-button" data-roving aria-label={m['dict.lookup']()} title={m['dict.lookup']()} data-testid={mark ? 'pv8-mark-lookup' : 'pv8-lookup'} {disabled} onmousedown={keep} onclick={onlookup}>
			<Icon name="search" />
		</button>
	{/if}
	{@render wordbook?.()}
	<button type="button" class="pv4-button" data-roving aria-label={mark ? (hasNote ? m['pv8.edit_comment']() : m['pv8.add_comment']()) : m['pv8.comment']()} title={mark ? (hasNote ? m['pv8.edit_comment']() : m['pv8.add_comment']()) : m['pv8.comment']()} {disabled} onmousedown={keep} onclick={oncomment}>
		<Icon name="message" />
	</button>
	<button type="button" class="pv4-button" data-roving aria-label={m['pv8.copy']()} title={m['pv8.copy']()} {disabled} onmousedown={keep} onclick={oncopy}>
		<Icon name="copy" />
	</button>
	{#if onbookmark}
		<button type="button" class="pv4-button" data-roving aria-label={m['pv8.bookmark']()} title={m['pv8.bookmark']()} {disabled} onmousedown={keep} onclick={onbookmark}>
			<Icon name="bookmark-plus" />
		</button>
	{/if}
	{#if mark && ondelete}
		<button type="button" class="pv4-button" data-roving aria-label={m['pv8.delete']()} title={m['pv8.delete']()} {disabled} onmousedown={keep} onclick={ondelete}>
			<Icon name="trash" />
		</button>
	{/if}
	{#if paletteOpen}
		<div use:fitPalette={{ anchor, bounds }} class="pv8-palette-popover">
			<ColorPalette
				value={paletteValue}
				label={paletteOpen === 'underline' ? m['rp3.line_colors']() : m['pv8.highlight_colors']()}
				autofocus
				{disabled}
				onpick={(picked) => {
					const style = paletteOpen;
					if (!style) return;
					paletteOpen = null;
					onpick(style, picked);
					styleGroup?.querySelector<HTMLElement>(`[data-mark-style="${style}"]`)?.focus();
				}}
			/>
		</div>
	{/if}
</div>
