<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import type { FoliateReader } from '../foliate.js';
	import type { ReaderController } from '../session/reader-controller.svelte.js';
	import type { HighlightStyle, ReaderSelection } from '../types.js';
	import { noteColor, type MarkColor } from '../annotations.js';
	import SelectionToolbar from '../pdf/marks/SelectionToolbar.svelte';
	import LookupPanel from '#lib/dictionary/LookupPanel.svelte';
	import type { LookupSource, WordKind } from '#lib/words/api.js';
	import { intersects, type RectLike } from '../pdf/marks/floating.js';
	import { markColors } from '../pdf/marks/mark-colors.svelte.js';
	import '../pdf/marks/marks.css';
	import WordbookAction from '../toolbar/WordbookAction.svelte';
	import { lookupKind } from '../wordbook-selection.js';

	let { engine, controller, surface, cancomment, oncomment, onerror }: {
		engine: FoliateReader;
		controller: ReaderController;
		surface: HTMLElement;
		cancomment: () => boolean | Promise<boolean>;
		oncomment: (highlightId: string) => void;
		onerror: (message: string) => void;
	} = $props();

	let host = $state<HTMLDivElement>();
	let chosen = $state.raw<ReaderSelection | null>(null);
	let anchor = $state<RectLike | null>(null);
	let bounds = $state<RectLike>({ left: 0, top: 0, right: 0, bottom: 0 });
	/** The mark the style button just landed, so a swatch recolours it instead of writing again. */
	let applied = $state<{ ids: string[]; style: HighlightStyle } | null>(null);
	let working = $state(false);
	// Save notifications can resize/reflow the iframe after controls collapsed its native range.
	let wordbookPinned = false;
	let status = $state('');
	let lookup = $state.raw<{ text: string; anchor: RectLike; kind: WordKind; source: LookupSource; selection: ReaderSelection } | null>(null);
	let dismissedSelection: ReaderSelection | null = null;
	const busy = $derived(working || controller.busy);
	const lookupable = $derived(chosen ? lookupKind(chosen.text, chosen.paragraphCount) : null);
	const toolbarFocused = () => !!host?.contains(document.activeElement);

	function sameSelection(a: ReaderSelection | null, b: ReaderSelection | null) {
		return a === b || (!!a && !!b && a.text === b.text && JSON.stringify(a.locator) === JSON.stringify(b.locator));
	}

	// Scroll/resize can transiently collapse an iframe's native selection while the
	// captured controller selection is still valid. Keep the palette for those events;
	// real selection changes and outside clicks still dismiss it.
	const keepsSelection = () => !!chosen && !!controller.selection && sameSelection(chosen, controller.selection);

	function dismiss(clear = false) {
		wordbookPinned = false;
		const focus = toolbarFocused();
		dismissedSelection = controller.selection;
		chosen = null;
		anchor = null;
		applied = null;
		if (clear) engine.clearSelection();
		if (focus) surface.focus({ preventScroll: true });
	}

	$effect(() => {
		if (markColors.storageError) onerror(m['pv5.preference_error']());
	});

	$effect(() => {
		const reader = engine;
		const viewport = surface;
		let frame = 0;
		let disposed = false;
		const refresh = (geometryEvent = false) => {
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(() => {
				if (disposed) return;
				bounds = viewport.getBoundingClientRect();
				const rect = reader.getSelectionBounds();
				if (!rect) {
					// A scroll or resize can collapse an iframe's native selection for a frame
					// while the captured selection is still valid. Keep the palette then;
					// a real selection change still dismisses it.
					if (!toolbarFocused() && !wordbookPinned && !(geometryEvent && keepsSelection())) dismiss();
					return;
				}
				const active = document.activeElement;
				if (active && active !== document.body && !viewport.contains(active) && !toolbarFocused() && !wordbookPinned) {
					dismiss();
					return;
				}
				if ((!intersects(rect, bounds) || !controller.selection) && !wordbookPinned) {
					dismiss();
					return;
				}
				if (dismissedSelection === controller.selection) return;
				if (controller.selection && !sameSelection(chosen, controller.selection)) wordbookPinned = false;
				chosen = controller.selection;
				anchor = rect;
			});
		};
		const outside = (event: Event) => {
			if (event.composedPath().includes(host!)) return;
			if (wordbookPinned && event.type === 'focusin' && (event.target === document.body || event.target === document.documentElement)) return;
			if (!event.composedPath().includes(viewport)) dismiss();
		};
		const keydown = (event: KeyboardEvent) => {
			if (!chosen || event.defaultPrevented) return;
			if (event.key === 'Escape') {
				event.preventDefault();
				dismiss(true);
			} else if (event.key === 'Tab' && !event.shiftKey && !toolbarFocused()) {
				event.preventDefault();
				host?.querySelector<HTMLButtonElement>('[data-roving]')?.focus({ preventScroll: true });
			}
		};
		const unsubscribe = reader.subscribeSelection((reason) => {
			// A new or collapsed selection inside the book frame closes the dictionary panel.
			if (reason !== 'geometry' && lookup && !sameSelection(controller.selection, lookup.selection)) lookup = null;
			if (reason === 'geometry' && !reader.getSelectionBounds() && !wordbookPinned && !keepsSelection()) dismiss();
			refresh(reason === 'geometry');
		});
		const unsubscribeKeyboard = reader.subscribeSelectionKeyboard(keydown);
		// Scroll/resize must also dismiss a pinned palette if the text no longer has live bounds.
		const geometry = () => {
			if (!reader.getSelectionBounds() && !wordbookPinned && !keepsSelection()) dismiss();
			refresh(true);
		};
		const observer = new ResizeObserver(geometry);
		observer.observe(viewport);
		window.addEventListener('resize', geometry);
		window.addEventListener('scroll', geometry, true);
		document.addEventListener('pointerdown', outside, true);
		document.addEventListener('focusin', outside);
		document.addEventListener('keydown', keydown);
		refresh();
		return () => {
			disposed = true;
			cancelAnimationFrame(frame);
			unsubscribe();
			unsubscribeKeyboard();
			observer.disconnect();
			window.removeEventListener('resize', geometry);
			window.removeEventListener('scroll', geometry, true);
			document.removeEventListener('pointerdown', outside, true);
			document.removeEventListener('focusin', outside);
			document.removeEventListener('keydown', keydown);
		};
	});

	async function run(action: () => Promise<void>, failure = m['reader.error.save']()) {
		if (busy) return;
		working = true;
		status = '';
		onerror('');
		try {
			await action();
		} catch (error) {
			console.error('Reflow selection action failed', error);
			onerror(failure);
		} finally {
			working = false;
		}
	}

	function mark(style: HighlightStyle, color?: MarkColor) {
		const selection = chosen;
		if (!selection) return;
		// Plain highlights keep the remembered palette mark.
		const ink = color ?? markColors.get(style);
		void run(async () => {
			const result = await controller.addHighlight(selection, ink, style);
			if (!result) return;
			// The toolbar and its palette stay on the text so the ink can be changed right away.
			applied = { ids: [result.id], style };
			status = m['pv8.marked']();
		});
	}

	/** A comment takes the note colour key so its mark and its sticky note share one tint. */
	async function commentOnSelection() {
		const selection = chosen;
		if (!selection || !await cancomment()) return;
		void run(async () => {
			const note = await controller.addNote(selection, noteColor());
			if (!note) return;
			// The card owns the comment now, so the toolbar goes away with the selection.
			oncomment(note.id);
			dismiss(true);
		});
	}

	function bookmark() {
		const selection = chosen;
		if (!selection) return;
		void run(async () => {
			const saved = await controller.addBookmark({
				label: selection.text.replace(/\s+/g, ' ').trim().slice(0, 80),
				at: selection
			});
			if (saved) {
				dismiss(true);
				status = m['ux6.saved']();
			}
		});
	}

	function openLookup() {
		const selection = chosen;
		if (!selection || !anchor) return;
		const kind = lookupKind(selection.text, selection.paragraphCount);
		if (!kind) return;
		lookup = {
			text: selection.text,
			anchor,
			kind,
			selection,
			source: {
				book_file_id: controller.file?.id ?? null,
				locator: selection.locator,
				fraction: selection.fraction,
				...(selection.chapter ? { chapter: selection.chapter } : {})
			}
		};
	}

	function copy() {
		const selection = chosen;
		if (!selection) return;
		void run(async () => {
			let copied = false;
			try {
				await navigator.clipboard.writeText(selection.text);
				copied = true;
			} catch {
				const area = document.createElement('textarea');
				area.value = selection.text;
				area.readOnly = true;
				area.style.cssText = 'position:fixed;opacity:0;left:0;top:0';
				const active = document.activeElement as HTMLElement | null;
				document.body.append(area);
				area.select();
				try {
					copied = document.execCommand('copy');
				} finally {
					area.remove();
					active?.focus({ preventScroll: true });
				}
			}
			if (!copied) throw new Error('The clipboard rejected the selected text.');
			status = m['pv8.copied']();
		}, m['pv8.copy_failed']());
	}
</script>

<div bind:this={host} class="reflow-selection-toolbar">
	{#if chosen && anchor && !lookup}
		<SelectionToolbar {anchor} {bounds} highlightColor={markColors.get('highlight')} lineColor={markColors.get('underline')}
			disabled={busy} oncopy={copy} onlookup={lookupable ? openLookup : undefined} onmark={mark} oncomment={commentOnSelection}
			onbookmark={bookmark} onpick={(style, color: MarkColor) => {
				markColors.set(style, color);
				const landed = applied && applied.style === style ? applied : null;
				if (!landed) {
					mark(style, color);
					return;
				}
				// The style button already landed this mark, so a swatch only recolours what is on the page.
				void run(async () => {
					for (const id of landed.ids) {
						const row = controller.highlights.find((item) => item.id === id && !item.deleted_at);
						if (row) await controller.updateHighlight(row, { color });
					}
				});
			}}
			onescape={() => dismiss(true)}>
			{#snippet wordbook()}
				<WordbookAction {controller} classify capture={() => chosen} onretain={() => { wordbookPinned = true; }}
					onadded={() => dismiss(true)} />
			{/snippet}
		</SelectionToolbar>
	{/if}
	{#if lookup}
		<LookupPanel text={lookup.text} anchor={lookup.anchor} {bounds} bookId={controller.book?.id ?? 0} kind={lookup.kind} source={lookup.source} bookLanguage={controller.book?.language ?? null}
			onclose={(restoreFocus) => {
				lookup = null;
				if (restoreFocus) surface.focus({ preventScroll: true });
			}} />
	{/if}
	<p class="sr-only" role="status">{status}</p>
</div>

<style>
	.reflow-selection-toolbar { display: contents; }
</style>
