<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { canonicalColor, isNoteRow, markGroup, noteColor, type MarkColor, type NoteColor } from '../../annotations.js';
	import { isPdfLocator, type Highlight, type HighlightStyle, type ReaderSelection } from '../../types.js';
	import type { HighlightWriteResult } from '../../session/reader-controller.svelte.js';
	import type { NormalizedRect } from '../types.js';
	import { beginFlowSelection, finishFlowSelection, flowSelectionAnchor, updateFlowSelection, type FlowSession } from '../ocr/flow-selection.js';
	import { getPdfReaderContext } from '../context.js';
	import { toFraction } from '../progress.js';
	import OcrStatusChip from '../ocr/OcrStatusChip.svelte';
	import OcrManualButton from '../ocr/OcrManualButton.svelte';
	import type { OcrStatus } from '../ocr/status.js';
	import { intersects, unionRect, type RectLike } from './floating.js';
	import { capturePdfSelection, type PdfSelection, type PdfSelectionPart } from './selection.js';
	import { changedPages, textMarkPainter, textMarks } from './text-mark-painter.js';
	import { outlineIndex, sectionTitleAt, warmOutlineIndex } from '../sidebar/toc/outline-model.js';
	import { wireOcr, type OcrWiring } from './ocr-wiring.js';
	import { markColors } from './mark-colors.svelte.js';
	import { markSelection } from './mark-selection.js';
	import SelectionToolbar from './SelectionToolbar.svelte';
	import CommentPopover from './CommentPopover.svelte';
	import LookupPanel from '#lib/dictionary/LookupPanel.svelte';
	import type { LookupSource, WordKind } from '#lib/words/api.js';
	import './marks.css';
	import WordbookAction from '../../toolbar/WordbookAction.svelte';
	import { lookupKind, pdfWordbookSelection } from '../../wordbook-selection.js';

	const ctx = getPdfReaderContext();
	const { engine, controller } = ctx;

	interface CommentTarget {
		highlightId: string;
		/** Last committed comment body; the editor's baseline, replaced on every successful save. */
		initial: string;
		/** Live textarea text, kept so a re-render or anchor refresh cannot drop the draft. */
		draft: string;
		/** Committed image attachment hash; the editor's other baseline. */
		initialAsset: string | null;
		/** Live image hash, including an upload that has not been saved yet. */
		asset: string | null;
		editing: boolean;
		/** Sticky-note tint chosen for this comment; it is the comment's row colour. */
		color: NoteColor;
		/** This card created its own note row, so closing it empty takes that row back. */
		created: boolean;
		anchor: RectLike;
	}

	let bounds = $state<RectLike>({ left: 0, top: 0, right: 0, bottom: 0 });
	let selection = $state.raw<PdfSelection | null>(null);
	let wordbookChosen = $state.raw<ReaderSelection | null>(null);
	let markTarget = $state<{ id: string; anchor: RectLike } | null>(null);
	let comment = $state<CommentTarget | null>(null);
	/** Set while the popover's own save is in flight, so unrelated controller work cannot freeze it. */
	let saving = $state(false);
	let error = $state<string | null>(null);
	const commentRow = $derived(comment ? controller.highlights.find((row) => row.id === comment?.highlightId && !row.deleted_at) ?? null : null);
	let lookup = $state.raw<{ text: string; anchor: RectLike; kind: WordKind; source: LookupSource } | null>(null);
	let toast = $state<{ message: string; undo: () => void } | null>(null);
	let working = $state(false);
	let ocrStatus = $state<OcrStatus>({ state: 'idle' });
	let wiring = $state.raw<OcrWiring | null>(null);
	let hoveredPage: number | null = null;
	let hoverPoint: { x: number; y: number } | null = null;
	let pointerInside = false;
	let flowRects = new Map<number, NormalizedRect[]>();
	/** The mark the last style button landed, so the palette recolours it instead of landing again. */
	let applied: { ids: string[]; style: HighlightStyle } | null = null;
	const lookupable = $derived(selection ? lookupKind(selection.text) : null);

	/** Opens the dictionary for text the toolbar already nailed down; its locator is the source. */
	function openLookupFor(chosen: ReaderSelection | null, anchor: RectLike) {
		if (!chosen) return;
		const kind = lookupKind(chosen.text);
		if (!kind) return;
		lookup = {
			text: chosen.text,
			anchor,
			kind,
			source: {
				book_file_id: controller.file?.id ?? null,
				locator: chosen.locator,
				fraction: chosen.fraction,
				...(chosen.chapter ? { chapter: chosen.chapter } : {})
			}
		};
	}

	function openLookup() {
		if (!selection) return;
		openLookupFor(pdfWordbookSelection(selection, engine.state.pageCount, selection.text), selection.anchor);
	}
	let flowSession: FlowSession | null = null;
	let customSelection = false;

	const marks = $derived(textMarks(controller.highlights, controller.file?.id));
	const markRow = $derived(markTarget ? controller.highlights.find((row) => row.id === markTarget!.id && !row.deleted_at) ?? null : null);
	/** The marked range rebuilt as a selection, so a mark can offer the non-mark actions too. */
	const markChosen = $derived(markSelection(markRow));
	const markLookupable = $derived(!!markChosen && !!lookupKind(markChosen.text));
	const busy = $derived(working || controller.busy);

	let signatures = new Map<string, string>();
	$effect(() => {
		const { pages, signatures: next } = changedPages(signatures, marks);
		signatures = next;
		for (const page of pages) engine.pageLayers.repaint(page);
	});

	$effect(() => {
		const tool = ctx.tool.current;
		wiring?.update(ctx.ocr.auto, tool);
		if (tool !== 'select') {
			if (flowSession) {
				try { flowSession.layer.releasePointerCapture(flowSession.pointerId); } catch { /* already released */ }
				flowSession = null;
			}
			paintFlow(null);
		}
	});

	$effect(() => {
		if (markTarget && !markRow) markTarget = null;
	});

	$effect(() => {
		// Deleting the comment that owns an open card closes it without saving or reviving anything.
		if (comment && !commentRow) {
			comment = null;
			error = null;
			saving = false;
			paintFlow(null);
			customSelection = false;
			focusViewport();
		}
	});

	$effect(() => {
		if (markColors.storageError) ctx.announce(m['pv5.preference_error']());
	});

	$effect(() => {
		// Reading the current file keeps this reactive: a different document on the same engine
		// instance must warm its own outline before the next mark stores a chapter.
		void controller.file?.id;
		const pdf = engine.pdf;
		if (!pdf) return;
		const abort = new AbortController();
		// Warm the outline index so `readerSelection` can resolve the section title synchronously.
		// A missing or unreadable outline only costs the chapter label, never the mark itself.
		void warmOutlineIndex(pdf, abort.signal).catch(() => {});
		return () => abort.abort();
	});

	const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
	async function idle() {
		while (controller.busy) await sleep(25);
	}

	function clientRect(element: Element): RectLike {
		const { left, top, right, bottom } = element.getBoundingClientRect();
		return { left, top, right, bottom };
	}

	function paintFlow(next: PdfSelection | null) {
		const pages = new Set(flowRects.keys());
		flowRects = new Map();
		if (next) {
			for (const part of next.parts) {
				flowRects.set(part.page, part.rects);
				pages.add(part.page);
			}
		}
		for (const page of pages) engine.pageLayers.repaint(page);
		selection = next;
		applied = null;
		customSelection = !!next;
		wordbookChosen = next ? pdfWordbookSelection(next, engine.state.pageCount, next.text) : null;
		if (next) markTarget = null;
	}

	function pageAtPoint(x: number, y: number): number | null {
		const target = document.elementFromPoint(x, y);
		if (!(target instanceof Element)) return null;
		const div = target.closest<HTMLElement>('.page[data-page-number]');
		if (!div || !engine.viewport.contains(div)) return null;
		const page = Number(div.dataset.pageNumber);
		return Number.isSafeInteger(page) && page > 0 ? page : null;
	}

	function pageAtEvent(event: PointerEvent): number | null {
		return pageAtPoint(event.clientX, event.clientY);
	}

	function recognizePage(page: number | null = null) {
		const target = page ?? hoveredPage ?? engine.state.page;
		if ((ocrStatus.state === 'loading' || ocrStatus.state === 'recognizing') && ocrStatus.page === target) return;
		wiring?.request(target);
	}

	function markAnchor(id: string): RectLike | null {
		// A comment paints no text ink, so its marker is the only element a reflow can follow.
		return unionRect([...engine.viewport.querySelectorAll(`.reader-pdf-highlight[data-annotation-id="${CSS.escape(id)}"], .pv-mark-comment[data-annotation-id="${CSS.escape(id)}"]`)].map(clientRect));
	}

	function capture() {
		if (ctx.tool.current !== 'select') {
			selection = null;
			applied = null;
			wordbookChosen = null;
			return;
		}
		// Native select controls can collapse the range; their actions retain the captured page geometry.
		if (document.activeElement?.closest('.pv8-toolbar') && selection) return;
		const native = document.getSelection();
		const nativeText = native && !native.isCollapsed ? native.toString() : '';
		if (customSelection && !nativeText) return;
		if (nativeText) paintFlow(null);
		const next = capturePdfSelection(native, engine);
		selection = next;
		applied = null;
		wordbookChosen = pdfWordbookSelection(next, engine.state.pageCount, document.getSelection()?.toString());
		if (next) markTarget = null;
	}

	let captureTimer: ReturnType<typeof setTimeout> | undefined;
	function scheduleCapture() {
		clearTimeout(captureTimer);
		captureTimer = setTimeout(capture, 120);
	}

	let frame = 0;
	function refresh() {
		cancelAnimationFrame(frame);
		frame = requestAnimationFrame(() => {
			bounds = clientRect(engine.viewport);
			if (selection) {
				if (customSelection) {
					const anchor = flowSelectionAnchor(engine, selection);
					if (anchor) selection = { ...selection, anchor };
				} else capture();
			}
			if (markTarget) {
				const anchor = markAnchor(markTarget.id);
				if (anchor) markTarget.anchor = anchor;
			}
			if (comment) {
				const anchor = markAnchor(comment.highlightId);
				if (anchor) comment.anchor = anchor;
			}
		});
	}

	function focusViewport() {
		engine.viewport.focus({ preventScroll: true });
	}

	function clearSelection() {
		const active = document.activeElement;
		if (flowSession) {
			try { flowSession.layer.releasePointerCapture(flowSession.pointerId); } catch { /* already released */ }
		}
		flowSession = null;
		paintFlow(null);
		applied = null;
		document.getSelection()?.removeAllRanges();
		if (!active || active === document.body || active.closest('.pv8-toolbar')) focusViewport();
	}

	/** `group` marks the page parts of one comment, so they are deleted and restored as a unit. */
	function readerSelection(part: PdfSelectionPart, group?: string): ReaderSelection {
		const offset = Math.min(...part.rects.map((rect) => rect.y));
		const pdf = engine.pdf;
		const chapter = pdf ? sectionTitleAt(outlineIndex(pdf), part.page, offset) : null;
		return {
			text: part.text,
			fraction: toFraction(part.page, offset, engine.state.pageCount),
			locator: { type: 'pdf', page: part.page, rects: part.rects, ...(group ? { group } : {}) },
			...(chapter ? { chapter } : {})
		};
	}

	/** One row per page part, sequentially; a failure restores the rows that existed before the action. */
	async function createMarks(chosen: PdfSelection, color: MarkColor, style: HighlightStyle, snapshot: Highlight[]): Promise<HighlightWriteResult[] | null> {
		const results: HighlightWriteResult[] = [];
		for (const part of chosen.parts) {
			await idle();
			const result = await controller.addHighlight(readerSelection(part), color, style);
			if (!result) {
				await controller.restoreHighlights(snapshot);
				return null;
			}
			results.push(result);
		}
		return results;
	}

	async function run(action: () => Promise<void>) {
		if (working) return;
		working = true;
		try {
			await action();
		} catch (error) {
			console.error('PDF mark action failed', error);
		} finally {
			working = false;
		}
	}

	async function copyText(text: string) {
		let copied = false;
		try {
			await navigator.clipboard.writeText(text);
			copied = true;
		} catch {
			const area = document.createElement('textarea');
			area.value = text;
			area.setAttribute('readonly', '');
			Object.assign(area.style, { position: 'fixed', top: '0', left: '0', opacity: '0' });
			const active = document.activeElement as HTMLElement | null;
			document.body.append(area);
			area.select();
			try {
				copied = document.execCommand('copy');
			} catch {
				copied = false;
			}
			area.remove();
			active?.focus({ preventScroll: true });
		}
		ctx.announce(copied ? m['pv8.copied']() : m['pv8.copy_failed']());
	}

	function mark(style: HighlightStyle, color = markColors.get(style)) {
		const chosen = selection;
		if (!chosen) return;
		const snapshot = controller.highlights;
		void run(async () => {
			const created = await createMarks(chosen, color, style, snapshot);
			if (!created) return;
			// The toolbar and its palette stay on the text so the ink can be changed right away.
			applied = { ids: created.map((row) => row.id), style };
			ctx.announce(m['pv8.marked']());
		});
	}

	/** Loads a comment that already exists into the popover, after saving the one that was open. */
	function openCommentCard(highlightId: string, anchor: RectLike, created = false) {
		flushComment(comment, comment?.draft ?? '', comment?.asset ?? null);
		// A mark without a body inherits its own hue, so saving the first comment cannot recolour it.
		const row = controller.highlights.find((highlight) => highlight.id === highlightId && !highlight.deleted_at);
		const body = row?.body_md ?? '';
		const asset = row?.asset_sha256 ?? null;
		markTarget = null;
		error = null;
		comment = {
			highlightId, initial: body, draft: body, initialAsset: asset, asset, editing: body.trim() !== '' || !!asset,
			color: noteColor(row ? canonicalColor(row.color) : undefined), created, anchor
		};
	}

	/** The selection a comment anchors on: the last page part, carrying the whole selected text. */
	function noteSelection(chosen: PdfSelection): ReaderSelection | null {
		const part = chosen.parts.at(-1);
		if (!part) return null;
		return { ...readerSelection(part), text: chosen.text };
	}

	function commentOnSelection() {
		const chosen = selection;
		if (!chosen) return;
		const at = noteSelection(chosen);
		if (!at) return;
		void run(async () => {
			// Highlights and notes share one palette, so the marker and the card use the same name.
			const color = noteColor();
			const created = await controller.addNote(at, color);
			if (!created) return;
			clearSelection();
			comment = {
				highlightId: created.id, initial: '', draft: '', initialAsset: null, asset: null,
				editing: false, color, created: true, anchor: markAnchor(created.id) ?? chosen.anchor
			};
			error = null;
		});
	}

	/** The note already anchored on the same range end as `row`, if any. */
	function noteOnMark(row: Highlight): Highlight | null {
		const anchor = anchorKey(row.locator);
		return controller.highlights.find((item) => !item.deleted_at && item.book_file_id === row.book_file_id &&
			isNoteRow(item) && anchorKey(item.locator) === anchor) ?? null;
	}

	/** Stable identity of a range: the locator without its note flag, which is what makes it an anchor. */
	function anchorKey(locator: Highlight['locator']): string {
		if (typeof locator !== 'object' || locator === null || Array.isArray(locator)) return JSON.stringify(locator);
		const { note: _note, ...rest } = locator as Record<string, unknown>;
		return JSON.stringify(rest);
	}

	/** Opens the comment at the end of a mark, creating a standalone note row when none exists. */
	function commentOnMark(row: Highlight, anchor: RectLike) {
		const existing = noteOnMark(row);
		if (existing) {
			openCommentCard(existing.id, markAnchor(existing.id) ?? anchor);
			return;
		}
		const chosen = markSelection(row);
		if (!chosen) return;
		const locator = chosen.locator;
		const last = isPdfLocator(locator) ? locator.rects?.at(-1) : undefined;
		// A comment anchors on the range end, so it never moves when the text length changes.
		const at: ReaderSelection = last && isPdfLocator(locator)
			? { ...chosen, locator: { type: 'pdf', page: locator.page, rects: [last] } }
			: chosen;
		const color = noteColor();
		void run(async () => {
			const created = await controller.addNote(at, color);
			if (!created) return;
			markTarget = null;
			comment = {
				highlightId: created.id, initial: '', draft: '', initialAsset: null, asset: null,
				editing: false, color, created: true, anchor: markAnchor(created.id) ?? anchor
			};
			error = null;
		});
	}

	/** Saves one bookmark for a range the caller already resolved. */
	function saveBookmark(at: ReaderSelection, page: number, label: string, done?: () => void) {
		void run(async () => {
			await idle();
			const saved = await controller.addBookmark({ label: label.replace(/\s+/g, ' ').trim().slice(0, 80), at });
			if (!saved) return;
			done?.();
			ctx.announce(m['pv8.bookmarked']({ page }));
		});
	}

	function bookmarkSelection() {
		const chosen = selection;
		if (!chosen) return;
		const first = chosen.parts[0];
		saveBookmark(readerSelection(first), first.page, chosen.text, clearSelection);
	}

	/** A mark carries its own range, so bookmarking it needs no live selection. */
	function bookmarkMark(row: Highlight) {
		const at = markSelection(row);
		if (!at || !isPdfLocator(at.locator)) return;
		saveBookmark(at, at.locator.page, at.text);
	}

	/**
	 * Auto-saves the open comment on every close path, so dismissing the card never drops text.
	 * A blank body writes nothing; a comment this card created is dropped instead, since an empty
	 * note anchor is invisible outside its own marker.
	 */
	function flushComment(target: CommentTarget | null, body: string, asset: string | null): void {
		if (!target) return;
		if (body !== target.initial || asset !== target.initialAsset) {
			controller.flushNoteDraft({
				id: target.highlightId, highlightId: target.highlightId, body, original: target.initial,
				editing: target.editing, color: target.color,
				assetSha256: asset, originalAsset: target.initialAsset
			});
			// The queued write took this body and image, so flushing unchanged content must not upsert again.
			target.initial = body;
			target.initialAsset = asset;
		}
		if (!body.trim() && !asset && target.created) {
			// Takes back the note row the Comment action created for an empty card.
			void (async () => {
				await idle();
				const row = controller.highlights.find((item) => item.id === target.highlightId);
				if (row) await controller.removeHighlight(row, { confirm: false });
			})();
		}
	}

	function openComment(highlightId: string, anchor: RectLike) {
		openCommentCard(highlightId, anchor, false);
	}

	function saveComment(body: string, asset: string | null) {
		const target = comment;
		if (!target) return;
		error = null;
		void run(async () => {
			saving = true;
			try {
				await idle();
				const saved = await controller.saveNote({
					id: target.highlightId, highlightId: target.highlightId, body, original: target.initial, editing: target.editing, color: target.color,
					assetSha256: asset, originalAsset: target.initialAsset
				});
				if (!saved) {
					error = m['reader.error.save']();
					return;
				}
				error = null;
				// Keep the popover open on the saved comment: `draft`/`initial` both take the committed body
				// and a later Cancel must not take back the now-filled note row.
				comment = { ...target, draft: body, asset, initial: body, initialAsset: asset, editing: true, created: false };
				ctx.announce(m['pv8.comment_saved']());
			} finally {
				saving = false;
			}
		});
	}

	function changeCommentColor(color: NoteColor) {
		const target = comment;
		if (!target) return;
		const previous = target.color;
		error = null;
		target.color = color;
		const row = commentRow;
		if (!row || color === previous) return;
		void run(async () => {
			await idle();
			if (await controller.updateNoteColor(row, color)) return;
			target.color = previous;
			error = m['reader.error.save']();
		});
	}

	function deleteComment() {
		const row = commentRow;
		if (!comment || !row) return;
		error = null;
		// Deleting inside `run` keeps the popover locked while the confirmation and the write are
		// pending; a declined or failed delete leaves it open so the comment is still there to read.
		// One comment is one annotation, so `removeHighlight` deletes the whole group after one confirm.
		void run(async () => {
			saving = true;
			try {
				await idle();
				if (await controller.removeHighlight(row) !== true) return;
				comment = null;
				focusViewport();
			} finally {
				saving = false;
			}
		});
	}

	function cancelComment(body: string, asset: string | null) {
		const target = comment;
		if (target) {
			target.draft = body;
			target.asset = asset;
		}
		comment = null;
		error = null;
		saving = false;
		// A capture-driven selection lives outside the DOM, so clearing the range alone leaves the
		// toolbar armed for a stale selection. Mirrors the early return in `capture()`.
		if (customSelection || flowSession) {
			selection = null;
			customSelection = false;
		}
		flushComment(target, body, asset);
		focusViewport();
	}

	let toastTimer: ReturnType<typeof setTimeout> | undefined;
	function showToast(message: string, undo: () => void) {
		clearTimeout(toastTimer);
		toast = { message, undo };
		ctx.announce(message);
		toastTimer = setTimeout(() => { toast = null; }, 6000);
	}

	function deleteMark(row: Highlight) {
		// A comment spans every page part: the delete, its confirmation and the undo all move the group.
		const key = markGroup(row);
		const rows = controller.highlights.filter((item) => !item.deleted_at && markGroup(item) === key);
		void run(async () => {
			await idle();
			// Only a comment asks first; a plain highlight keeps its single-step delete.
			if (!await controller.removeHighlight(row, { confirm: rows.some((item) => item.body_md.trim() || item.asset_sha256) })) return;
			markTarget = null;
			focusViewport();
			showToast(m['pv8.deleted'](), () => {
				clearTimeout(toastTimer);
				toast = null;
				void run(async () => {
					await idle();
					if (await controller.restoreDeletedAnnotation({ kind: 'mark', row, rows })) ctx.announce(m['pv8.restored']());
				});
			});
		});
	}

	function changeMark(row: Highlight, patch: { color?: MarkColor; style?: HighlightStyle }) {
		void run(async () => {
			await idle();
			if (await controller.updateHighlight(row, patch) && patch.color !== undefined) {
				markColors.set(row.style ?? 'highlight', patch.color);
			}
		});
	}

	onMount(() => {
		const viewport = engine.viewport;
		bounds = clientRect(viewport);
		const unregister = engine.pageLayers.register(textMarkPainter(() => marks, () => m['pv8.open_comment'](), () => engine.viewport));
		const unregisterFlow = engine.pageLayers.register({
			name: 'flow-selection',
			z: 2,
			paint({ page, layer, toCss }) {
				for (const rect of flowRects.get(page) ?? []) {
					const element = document.createElement('span');
					element.className = 'pv-flow-selection';
					Object.assign(element.style, toCss(rect));
					layer.append(element);
				}
			}
		});
		engine.setSelectionCapture(scheduleCapture);
		const unsubscribe = engine.subscribe(refresh);
		wiring = wireOcr(ctx, (status) => { ocrStatus = status; });
		ctx.ocr.setRequest((page) => recognizePage(page ?? null));
		ctx.setToolbarStatus('ocr', ocrChip);

		let down: { x: number; y: number } | null = null;
		let manualStart: { x: number; y: number; page: number | null; button: number; target: Element | null } | null = null;
		const onpointerdown = (event: PointerEvent) => {
			pointerInside = true;
			down = { x: event.clientX, y: event.clientY };
			const page = pageAtEvent(event);
			if (page !== null) {
				hoveredPage = page;
				hoverPoint = { x: event.clientX, y: event.clientY };
			}
			if (customSelection && !(event.target instanceof Element && event.target.closest('.pv8-floating, .pv-ocr-text'))) {
				clearSelection();
			}
			const flow = ctx.tool.current === 'select' ? beginFlowSelection(event, engine) : null;
			if (flow) {
				flowSession = flow;
				paintFlow(null);
				manualStart = null;
				return;
			}
			manualStart = {
				x: event.clientX, y: event.clientY, page, button: event.button,
				target: event.target instanceof Element ? event.target : null
			};
		};
		const onpointermove = (event: PointerEvent) => {
			pointerInside = true;
			const page = pageAtEvent(event);
			if (page !== null) {
				hoveredPage = page;
				hoverPoint = { x: event.clientX, y: event.clientY };
			}
			if (flowSession) {
				paintFlow(updateFlowSelection(flowSession, event, engine));
				return;
			}
		};
		const onpointerenter = (event: PointerEvent) => {
			pointerInside = true;
			const page = pageAtEvent(event);
			if (page !== null) {
				hoveredPage = page;
				hoverPoint = { x: event.clientX, y: event.clientY };
			}
		};
		const onpointerleave = () => { pointerInside = false; };
		const onscroll = () => {
			if (pointerInside && hoverPoint) {
				const page = pageAtPoint(hoverPoint.x, hoverPoint.y);
				if (page !== null) hoveredPage = page;
			}
			refresh();
		};
		const onpointerup = (event: PointerEvent) => {
			if (flowSession) {
				const active = flowSession;
				flowSession = null;
				manualStart = null;
				paintFlow(finishFlowSelection(active, event, engine));
				return;
			}
			const start = manualStart;
			manualStart = null;
			if (!start || start.button !== 0 || event.button !== 0) return;
			if (ctx.tool.current !== 'select') return;
			if (Math.hypot(event.clientX - start.x, event.clientY - start.y) <= 6) return;
			if (document.getSelection()?.isCollapsed === false) return;
			if (start.target?.closest('.reader-pdf-highlight, .pv-mark-comment, .pv8-floating, button, a, [role="dialog"]')) return;
			const page = start.page ?? pageAtEvent(event);
			if (page === null) return;
			const div = engine.pageElement(page);
			if (!div || div.dataset.scanned !== 'true' || div.querySelector('.pv-ocr-text')) return;
			wiring?.request(page);
		};
		const onpointercancel = () => {
			if (flowSession) {
				try { flowSession.layer.releasePointerCapture(flowSession.pointerId); } catch { /* already released */ }
				flowSession = null;
				paintFlow(null);
			}
			down = null;
			manualStart = null;
		};
		const onclick = (event: MouseEvent) => {
			const target = event.target instanceof Element ? event.target.closest<HTMLElement>('.reader-pdf-highlight, .pv-mark-comment') : null;
			const moved = down && Math.hypot(event.clientX - down.x, event.clientY - down.y) > 4;
			if (!target || moved) return;
			if (document.getSelection()?.isCollapsed === false) return;
			const id = target.dataset.annotationId!;
			const anchor = markAnchor(id) ?? clientRect(target);
			if (target.classList.contains('pv-mark-comment')) {
				// A comment marker opens its floating popover and nothing else, so the click must not also
				// reach the surface behind this viewport.
				event.preventDefault();
				event.stopPropagation();
				openComment(id, anchor);
			}
			else {
				flushComment(comment, comment?.draft ?? '', comment?.asset ?? null);
				comment = null;
				markTarget = { id, anchor };
			}
		};
		const ondocumentdown = (event: PointerEvent) => {
			if (customSelection && !(event.target instanceof Element && event.target.closest('.pv8-floating, .pv-ocr-text, .reader-pdf-highlight'))) {
				paintFlow(null);
			}
			if (!markTarget || !(event.target instanceof Element)) return;
			if (event.target.closest('.pv8-floating, .reader-pdf-highlight, .pv-mark-comment')) return;
			markTarget = null;
		};
		const onresize = () => refresh();
		// pdf.js text layers are tab stops, so Tab from inside the viewport jumps straight to the open toolbar.
		const onkeydown = (event: KeyboardEvent) => {
			if (event.key !== 'Tab' || event.shiftKey || event.altKey || event.ctrlKey || event.metaKey) return;
			if (!selection || comment || !intersects(selection.anchor, bounds) || !(event.target instanceof Node) || !viewport.contains(event.target)) return;
			const item = document.querySelector<HTMLElement>('[data-testid="pv8-selection-toolbar"] [data-roving][tabindex="0"]')
				?? document.querySelector<HTMLElement>('[data-testid="pv8-selection-toolbar"] [data-roving]');
			if (!item) return;
			event.preventDefault();
			item.focus();
		};
		viewport.addEventListener('keydown', onkeydown);
		viewport.addEventListener('pointerdown', onpointerdown);
		viewport.addEventListener('pointermove', onpointermove, { passive: true });
		viewport.addEventListener('pointerenter', onpointerenter);
		viewport.addEventListener('pointerleave', onpointerleave);
		// Capture phase: a marker click has to be claimed before it bubbles to the surface.
		viewport.addEventListener('click', onclick, { capture: true });
		viewport.addEventListener('scroll', onscroll, { passive: true });
		document.addEventListener('pointerup', onpointerup);
		document.addEventListener('pointerup', scheduleCapture);
		document.addEventListener('pointercancel', onpointercancel);
		document.addEventListener('keyup', scheduleCapture);
		document.addEventListener('pointerdown', ondocumentdown, true);
		window.addEventListener('resize', onresize);
		// Reader navigation and sidebar mode switches ask every guard; saving here is what makes the
		// close path silent instead of a discard prompt.
		const releaseDraftGuard = controller.registerDraftGuard(() => {
			flushComment(comment, comment?.draft ?? '', comment?.asset ?? null);
			return true;
		});
		return () => {
			releaseDraftGuard();
			clearTimeout(captureTimer);
			clearTimeout(toastTimer);
			cancelAnimationFrame(frame);
			viewport.removeEventListener('keydown', onkeydown);
			viewport.removeEventListener('pointerdown', onpointerdown);
			viewport.removeEventListener('pointermove', onpointermove);
			viewport.removeEventListener('pointerenter', onpointerenter);
			viewport.removeEventListener('pointerleave', onpointerleave);
			viewport.removeEventListener('click', onclick, { capture: true });
			viewport.removeEventListener('scroll', onscroll);
			document.removeEventListener('pointerup', onpointerup);
			document.removeEventListener('pointerup', scheduleCapture);
			document.removeEventListener('pointercancel', onpointercancel);
			document.removeEventListener('keyup', scheduleCapture);
			document.removeEventListener('pointerdown', ondocumentdown, true);
			window.removeEventListener('resize', onresize);
			engine.setSelectionCapture(null);
			unsubscribe();
			unregisterFlow();
			unregister();
			flowSession = null;
			flowRects = new Map();
			wiring?.dispose();
			wiring = null;
			ctx.ocr.setRequest(null);
			ctx.setToolbarStatus('ocr', null);
		};
	});
</script>

{#snippet ocrChip()}
	<OcrManualButton disabled={!wiring} onrecognize={() => recognizePage()} />
	<OcrStatusChip status={ocrStatus} />
{/snippet}

{#if selection && !comment && !lookup}
	<SelectionToolbar
		anchor={selection.anchor}
		{bounds}
		hidden={!intersects(selection.anchor, bounds)}
		highlightColor={markColors.get('highlight')}
		lineColor={markColors.get('underline')}
		disabled={busy}
		oncopy={() => { if (selection) void copyText(selection.text); }}
		onlookup={lookupable ? openLookup : undefined}
		onmark={(style) => mark(style)}
		oncomment={commentOnSelection}
		onbookmark={bookmarkSelection}
		onpick={(style, color) => {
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
		onescape={clearSelection}
	>
		{#snippet wordbook()}
			<WordbookAction {controller} classify
				capture={() => wordbookChosen}
				onadded={clearSelection} />
		{/snippet}
	</SelectionToolbar>
{/if}

{#if lookup}
	<LookupPanel
		text={lookup.text}
		anchor={lookup.anchor}
		{bounds}
		bookId={controller.book?.id ?? 0}
		kind={lookup.kind}
		source={lookup.source}
		bookLanguage={ctx.bookLanguage}
		onclose={(restoreFocus) => {
			lookup = null;
			if (restoreFocus) focusViewport();
		}}
	/>
{/if}

{#if markTarget && markRow && !comment && !lookup}
	{@const row = markRow}
	{#key row.id}
		<SelectionToolbar
			mark={row}
			anchor={markTarget.anchor}
			{bounds}
			highlightColor={markColors.get('highlight')}
			lineColor={markColors.get('underline')}
			disabled={busy}
			onstyle={(style) => changeMark(row, { style })}
			oncomment={() => { if (markTarget) commentOnMark(row, markTarget.anchor); }}
			oncopy={() => void copyText(row.text)}
			onlookup={markLookupable ? () => { if (markTarget) openLookupFor(markChosen, markTarget.anchor); } : undefined}
			onbookmark={markChosen ? () => bookmarkMark(row) : undefined}
			ondelete={() => deleteMark(row)}
			onpick={(_style, color) => changeMark(row, { color })}
			onescape={() => { markTarget = null; focusViewport(); }}
		>
			{#snippet wordbook()}
				{#if markChosen}
					<WordbookAction {controller} classify capture={() => markSelection(markRow)}
						onadded={() => { markTarget = null; focusViewport(); }} />
				{/if}
			{/snippet}
		</SelectionToolbar>
	{/key}
{/if}

{#if comment}
	{#key comment.highlightId}
		<CommentPopover
			anchor={comment.anchor}
			{bounds}
			initial={comment.initial}
			editing={comment.editing}
			color={comment.color}
			asset={comment.asset}
			disabled={working}
			saving={saving}
			error={error}
			onsave={saveComment}
			oncancel={cancelComment}
			onchange={(body, asset) => {
				if (!comment) return;
				comment.draft = body;
				comment.asset = asset;
			}}
			oncolor={changeCommentColor}
			ondelete={commentRow?.body_md.trim() || commentRow?.asset_sha256 ? deleteComment : undefined}
		/>
	{/key}
{/if}

{#if toast}
	<div class="pv8-toast" role="status" data-testid="pv8-toast">
		<span>{toast.message}</span>
		<button type="button" onclick={toast.undo}>{m['pv8.undo']()}</button>
	</div>
{/if}
