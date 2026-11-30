import { pointFromRotated, toRotated } from '../geometry.js';
import type { NormalizedPoint, NormalizedRect, PdfRotation } from '../types.js';
import type { RectLike } from '../marks/floating.js';
import { MAX_PART_RECTS, normalizeSelectionText, type PdfSelection } from '../marks/selection.js';
import { getFlowLayout, nearestFlowWord, selectFlowWords, type FlowLayout, type FlowWord } from './layout.js';
import { joinOcrWords } from './words.js';

interface FlowEngine {
	readonly viewport: HTMLElement;
	readonly state: { rotation: PdfRotation };
	pageElement(page: number): HTMLElement | null;
	hitTest(clientX: number, clientY: number): { page: number; point: NormalizedPoint } | null;
}

export interface FlowSession {
	page: number;
	layer: HTMLElement;
	pageDiv: HTMLElement;
	layout: FlowLayout;
	anchor: FlowWord;
	focus: FlowWord;
	start: NormalizedPoint;
	last: NormalizedPoint;
	moved: boolean;
	rectangle: boolean;
	pointerId: number;
}

function clampPoint(point: NormalizedPoint): NormalizedPoint {
	return { x: Math.min(1, Math.max(0, point.x)), y: Math.min(1, Math.max(0, point.y)) };
}

function pointFor(
	engine: FlowEngine,
	session: Pick<FlowSession, 'page' | 'pageDiv'>,
	clientX: number,
	clientY: number,
	hit: { page: number; point: NormalizedPoint } | null
): NormalizedPoint {
	if (hit?.page === session.page) return hit.point;
	const bounds = session.pageDiv.getBoundingClientRect();
	if (bounds.width <= 0 || bounds.height <= 0) return { x: 0, y: 0 };
	const shown = clampPoint({
		x: (clientX - bounds.left) / bounds.width,
		y: (clientY - bounds.top) / bounds.height
	});
	return pointFromRotated(shown, engine.state.rotation);
}

function rectangleOf(a: NormalizedPoint, b: NormalizedPoint): NormalizedRect {
	return {
		x: Math.min(a.x, b.x),
		y: Math.min(a.y, b.y),
		width: Math.abs(a.x - b.x),
		height: Math.abs(a.y - b.y)
	};
}

function clientRect(pageDiv: HTMLElement, rect: NormalizedRect, rotation: PdfRotation): RectLike {
	const shown = toRotated(rect, rotation);
	const bounds = pageDiv.getBoundingClientRect();
	return {
		left: bounds.left + shown.x * bounds.width,
		top: bounds.top + shown.y * bounds.height,
		right: bounds.left + (shown.x + shown.width) * bounds.width,
		bottom: bounds.top + (shown.y + shown.height) * bounds.height
	};
}

function selectionFrom(words: FlowWord[], engine: FlowEngine, pageDiv: HTMLElement, page: number): PdfSelection | null {
	const grouped = new Map<number, FlowWord[]>();
	for (const word of words) {
		const line = grouped.get(word.line) ?? [];
		line.push(word);
		grouped.set(word.line, line);
	}
	const parts = [...grouped.values()]
		.sort((a, b) => Math.min(...a.map((word) => word.order)) - Math.min(...b.map((word) => word.order)))
		.map((line) => {
			const left = Math.min(...line.map((word) => word.box.x));
			const top = Math.min(...line.map((word) => word.box.y));
			const right = Math.max(...line.map((word) => word.box.x + word.box.width));
			const bottom = Math.max(...line.map((word) => word.box.y + word.box.height));
			return {
				rect: { x: left, y: top, width: right - left, height: bottom - top },
				text: joinOcrWords([...line].sort((a, b) => a.order - b.order))
			};
		});
	const rects = parts.map((part) => part.rect).slice(0, MAX_PART_RECTS);
	if (!rects.length) return null;
	const text = normalizeSelectionText(parts.map((part) => part.text).join('\n'));
	if (!text) return null;
	return {
		parts: [{ page, rects, text }],
		text,
		anchor: clientRect(pageDiv, rects.at(-1)!, engine.state.rotation)
	};
}

/** Starts custom flow selection when the pointer lands on a ready OCR text layer. */
export function beginFlowSelection(event: PointerEvent, engine: FlowEngine): FlowSession | null {
	if (!event.isPrimary || event.button !== 0) return null;
	const target = event.target;
	if (!(target instanceof Element)) return null;
	const layer = target.closest<HTMLElement>('.pv-ocr-text');
	if (!layer) return null;
	const layout = getFlowLayout(layer);
	if (!layout || layout.fallback) return null;
	const pageDiv = layer.closest<HTMLElement>('.page[data-page-number]');
	const page = Number(pageDiv?.dataset.pageNumber);
	if (!pageDiv || !Number.isSafeInteger(page) || page < 1) return null;
	const hit = engine.hitTest(event.clientX, event.clientY);
	if (!hit || hit.page !== page) return null;
	const anchor = nearestFlowWord(layout, hit.point);
	if (!anchor) return null;
	event.preventDefault();
	document.getSelection()?.removeAllRanges();
	try {
		layer.setPointerCapture(event.pointerId);
	} catch {
		// Pointer capture is an optimization; document listeners still finish the selection.
	}
	return {
		page,
		layer,
		pageDiv,
		layout,
		anchor,
		focus: anchor,
		start: hit.point,
		last: hit.point,
		moved: false,
		rectangle: event.altKey,
		pointerId: event.pointerId
	};
}

export function updateFlowSelection(session: FlowSession, event: PointerEvent, engine: FlowEngine): PdfSelection | null {
	const hit = engine.hitTest(event.clientX, event.clientY);
	const point = pointFor(engine, session, event.clientX, event.clientY, hit);
	session.last = point;
	session.moved ||= Math.hypot(point.x - session.start.x, point.y - session.start.y) > 0.004;
	if (!session.moved) return null;
	let focus = nearestFlowWord(session.layout, point);
	if (!focus) focus = session.focus;
	// Do not jump across the gutter while the pointer is still inside it.
	const gutter = session.layout.gutter;
	if (!session.rectangle && gutter && point.x > gutter.x0 && point.x < gutter.x1) focus = session.focus;
	session.focus = focus;
	const rectangle = session.rectangle ? rectangleOf(session.start, point) : undefined;
	const words = selectFlowWords(session.layout, session.anchor, focus, rectangle);
	return selectionFrom(words, engine, session.pageDiv, session.page);
}

export function finishFlowSelection(session: FlowSession, event: PointerEvent, engine: FlowEngine): PdfSelection | null {
	const selection = updateFlowSelection(session, event, engine);
	try {
		session.layer.releasePointerCapture(session.pointerId);
	} catch {
		// The pointer may already have been released.
	}
	return selection;
}

/** Recomputes the floating toolbar anchor after scrolling or zooming. */
export function flowSelectionAnchor(engine: FlowEngine, selection: PdfSelection): RectLike | null {
	const part = selection.parts.at(-1);
	const rect = part?.rects.at(-1);
	if (!part || !rect) return null;
	const pageDiv = engine.pageElement(part.page);
	return pageDiv ? clientRect(pageDiv, rect, engine.state.rotation) : null;
}
