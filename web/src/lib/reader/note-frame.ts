import { placeAbove, type RectLike } from './pdf/marks/floating.js';

export interface NoteFrame {
	x: number;
	y: number;
	width: number;
	height: number;
}

/** Bounds are in the same coordinate space as the frame, origin 0,0. */
export interface NoteBounds {
	width: number;
	height: number;
}

export type ResizeEdge = 'n' | 's' | 'e' | 'w' | 'ne' | 'nw' | 'se' | 'sw';

export const NOTE_MIN_WIDTH = 240;
export const NOTE_MIN_HEIGHT = 200;
export const NOTE_GAP = 8;
export const NOTE_DEFAULT_WIDTH = 352;
export const NOTE_DEFAULT_HEIGHT = 300;

function clamp(value: number, min: number, max: number): number {
	return Math.max(min, Math.min(max, value));
}

/**
 * Clamps `frame` inside `bounds`, keeping `gap` px to every edge and never shrinking below the note minima.
 * Bounds smaller than the minima leave the frame at its minimum size pinned to the origin.
 */
export function clampNoteFrame(frame: NoteFrame, bounds: NoteBounds, gap = NOTE_GAP): NoteFrame {
	const width = clamp(frame.width, NOTE_MIN_WIDTH, Math.max(NOTE_MIN_WIDTH, bounds.width - gap * 2));
	const height = clamp(frame.height, NOTE_MIN_HEIGHT, Math.max(NOTE_MIN_HEIGHT, bounds.height - gap * 2));
	return {
		x: clamp(frame.x, gap, Math.max(gap, bounds.width - gap - width)),
		y: clamp(frame.y, gap, Math.max(gap, bounds.height - gap - height)),
		width,
		height
	};
}

/**
 * Applies a pointer delta to `start` for one of the eight resize edges. North/west edges move the origin and keep
 * the opposite edge fixed, south/east edges keep the origin and grow the frame; every edge honours the minima and
 * the `gap` inset of `bounds`.
 */
export function resizeNoteFrame(
	start: NoteFrame,
	dx: number,
	dy: number,
	edge: ResizeEdge,
	bounds: NoteBounds,
	gap = NOTE_GAP
): NoteFrame {
	let { x, y, width, height } = start;
	if (edge.includes('e')) {
		width = clamp(start.width + dx, NOTE_MIN_WIDTH, Math.max(NOTE_MIN_WIDTH, bounds.width - gap - x));
	}
	if (edge.includes('w')) {
		const right = start.x + start.width;
		x = clamp(start.x + dx, gap, Math.max(gap, right - NOTE_MIN_WIDTH));
		width = Math.max(NOTE_MIN_WIDTH, right - x);
	}
	if (edge.includes('s')) {
		height = clamp(start.height + dy, NOTE_MIN_HEIGHT, Math.max(NOTE_MIN_HEIGHT, bounds.height - gap - y));
	}
	if (edge.includes('n')) {
		const bottom = start.y + start.height;
		y = clamp(start.y + dy, gap, Math.max(gap, bottom - NOTE_MIN_HEIGHT));
		height = Math.max(NOTE_MIN_HEIGHT, bottom - y);
	}
	return { x, y, width, height };
}

/** Centres a note of `size` over `anchor` (flipping below when there is no room above) inside `viewport`. */
export function placeNoteFrame(
	anchor: RectLike,
	size: { width: number; height: number },
	viewport: RectLike,
	gap = NOTE_GAP
): NoteFrame {
	const placed = placeAbove(anchor, size, viewport, gap);
	return { x: placed.left, y: placed.top, width: size.width, height: size.height };
}

/** Default placement: top-right corner of the surface, capped to a surface that is smaller than the defaults. */
export function defaultNoteFrame(bounds: NoteBounds, gap = NOTE_GAP): NoteFrame {
	const width = Math.min(NOTE_DEFAULT_WIDTH, Math.max(NOTE_MIN_WIDTH, bounds.width - gap * 2));
	const height = Math.min(NOTE_DEFAULT_HEIGHT, Math.max(NOTE_MIN_HEIGHT, bounds.height - gap * 2));
	return { x: Math.max(gap, bounds.width - gap - width), y: gap, width, height };
}

// Frames are remembered per page session only; the map is module state so the module stays DOM-free at import time.
const rememberedFrames = new Map<string, NoteFrame>();

export function recallNoteFrame(key: string): NoteFrame | null {
	const frame = rememberedFrames.get(key);
	return frame ? { ...frame } : null;
}

export function rememberNoteFrame(key: string, frame: NoteFrame): void {
	rememberedFrames.set(key, { ...frame });
}

export interface NoteFrameParams {
	/** 'fixed' = viewport coords from params.bounds (PDF popover); 'absolute' = offsetParent coords (reflow popup). */
	mode: 'fixed' | 'absolute';
	key: string;
	anchor?: RectLike;
	bounds?: RectLike;
	/** When false the note keeps its CSS placement and ignores drag/resize; flipping it back places the note. */
	enabled?: boolean;
}

type GestureKind = { kind: 'drag' } | { kind: 'resize'; edge: ResizeEdge };
type Gesture = { pointerId: number; x: number; y: number; startFrame: NoteFrame } & GestureKind;

const HANDLE_BASE = 'position:absolute;touch-action:none;z-index:3;background:transparent;';

// Handles straddle the card box from the outside so they never cover the close button.
const HANDLE_SPECS: ReadonlyArray<{ edge: ResizeEdge; cursor: string; box: string }> = [
	{ edge: 'n', cursor: 'ns-resize', box: 'top:-5px;left:14px;right:14px;height:10px;' },
	{ edge: 'ne', cursor: 'nesw-resize', box: 'top:-6px;right:-6px;width:14px;height:14px;' },
	{ edge: 'e', cursor: 'ew-resize', box: 'top:14px;bottom:14px;right:-5px;width:10px;' },
	{ edge: 'se', cursor: 'nwse-resize', box: 'bottom:-6px;right:-6px;width:14px;height:14px;' },
	{ edge: 's', cursor: 'ns-resize', box: 'bottom:-5px;left:14px;right:14px;height:10px;' },
	{ edge: 'sw', cursor: 'nesw-resize', box: 'bottom:-6px;left:-6px;width:14px;height:14px;' },
	{ edge: 'w', cursor: 'ew-resize', box: 'top:14px;bottom:14px;left:-5px;width:10px;' },
	{ edge: 'nw', cursor: 'nwse-resize', box: 'top:-6px;left:-6px;width:14px;height:14px;' }
];

/**
 * Svelte action giving a floating note session-scoped drag-move and 8-way resize geometry. Writes inline
 * `left/top/width/height` only (never `transform`) so the card box matches the tracked frame.
 */
export function noteFrame(node: HTMLElement, params: NoteFrameParams) {
	let current: NoteFrameParams = { ...params };
	let frame: NoteFrame = { x: 0, y: 0, width: NOTE_DEFAULT_WIDTH, height: NOTE_DEFAULT_HEIGHT };
	let gesture: Gesture | null = null;
	// Set once a gesture ends, so later anchor/bounds updates cannot snap a frame the user placed.
	let userPlaced = false;
	let handles: HTMLElement[] = [];

	const listeners = new AbortController();

	/** Client rect the popover is clamped inside in fixed mode. */
	function fixedRect(): RectLike {
		return current.bounds ?? { left: 0, top: 0, right: window.innerWidth, bottom: window.innerHeight };
	}

	/**
	 * Surface measured from `node.offsetParent`. In absolute mode x/y are relative to that box, so
	 * `node.offsetLeft/offsetTop` and the returned size share one origin.
	 */
	function surfaceBounds(): NoteBounds {
		const parent = node.offsetParent;
		const host = parent instanceof HTMLElement ? parent : node.parentElement;
		return { width: host?.clientWidth ?? 0, height: host?.clientHeight ?? 0 };
	}

	/**
	 * Clamps `target` for the active mode. Fixed frames stay in client coordinates while `clampNoteFrame`
	 * measures from 0,0, so the frame is shifted into the bounds' local space, clamped, then shifted back.
	 */
	function clampFor(mode: NoteFrameParams['mode'], target: NoteFrame): NoteFrame {
		if (mode === 'fixed') {
			const rect = fixedRect();
			const local = clampNoteFrame(
				{ x: target.x - rect.left, y: target.y - rect.top, width: target.width, height: target.height },
				{ width: rect.right - rect.left, height: rect.bottom - rect.top }
			);
			return { x: local.x + rect.left, y: local.y + rect.top, width: local.width, height: local.height };
		}
		return clampNoteFrame(target, surfaceBounds());
	}

	/** Same translation as `clampFor`, applied to a pointer delta in fixed mode. */
	function resizeFor(mode: NoteFrameParams['mode'], start: NoteFrame, dx: number, dy: number, edge: ResizeEdge): NoteFrame {
		if (mode === 'fixed') {
			const rect = fixedRect();
			const local = resizeNoteFrame(
				{ x: start.x - rect.left, y: start.y - rect.top, width: start.width, height: start.height },
				dx, dy, edge, { width: rect.right - rect.left, height: rect.bottom - rect.top }
			);
			return { x: local.x + rect.left, y: local.y + rect.top, width: local.width, height: local.height };
		}
		return resizeNoteFrame(start, dx, dy, edge, surfaceBounds());
	}

	function initialFrame(): NoteFrame {
		const recalled = recallNoteFrame(current.key);
		if (recalled) return clampFor(current.mode, recalled);
		if (current.mode === 'fixed') {
			const rect = fixedRect();
			const centreX = (rect.left + rect.right) / 2;
			const centreY = (rect.top + rect.bottom) / 2;
			return placeNoteFrame(
				current.anchor ?? { left: centreX, top: centreY, right: centreX, bottom: centreY },
				{ width: NOTE_DEFAULT_WIDTH, height: NOTE_DEFAULT_HEIGHT },
				rect
			);
		}
		return defaultNoteFrame(surfaceBounds());
	}

	function applyFrame(next: NoteFrame): void {
		frame = next;
		node.style.width = `${next.width}px`;
		node.style.height = `${next.height}px`;
		node.style.left = `${next.x}px`;
		node.style.top = `${next.y}px`;
		if (current.mode === 'absolute') {
			// Keep inline right/bottom from fighting the pixel origin the frame is tracked in.
			node.style.right = 'auto';
			node.style.bottom = 'auto';
		}
	}

	function syncHandles(enabled: boolean): void {
		if (enabled && handles.length === 0) {
			handles = HANDLE_SPECS.map(({ edge, cursor, box }) => {
				const handle = document.createElement('div');
				handle.setAttribute('aria-hidden', 'true');
				handle.dataset.noteResize = edge;
				handle.style.cssText = `${HANDLE_BASE}cursor:${cursor};${box}`;
				node.append(handle);
				return handle;
			});
		} else if (!enabled && handles.length > 0) {
			for (const handle of handles) handle.remove();
			handles = [];
		}
	}

	function startGesture(event: PointerEvent, next: GestureKind): void {
		event.preventDefault();
		try {
			node.setPointerCapture(event.pointerId);
		} catch {
			// Capture is an optimisation; the window-level move/up listeners still finish the gesture.
		}
		gesture = { ...next, pointerId: event.pointerId, x: event.clientX, y: event.clientY, startFrame: { ...frame } };
	}

	function onPointerDown(event: PointerEvent): void {
		if (current.enabled === false || gesture || event.button !== 0 || !event.isPrimary) return;
		if (!(event.target instanceof Element)) return;
		const handle = event.target.closest('[data-note-resize]');
		if (handle && node.contains(handle)) {
			const edge = handle.getAttribute('data-note-resize') as ResizeEdge | null;
			if (!edge) return;
			startGesture(event, { kind: 'resize', edge });
			return;
		}
		if (!event.target.closest('[data-note-drag]') || event.target.closest('button')) return;
		startGesture(event, { kind: 'drag' });
	}

	function onPointerMove(event: PointerEvent): void {
		const active = gesture;
		if (!active || active.pointerId !== event.pointerId) return;
		event.preventDefault();
		const dx = event.clientX - active.x;
		const dy = event.clientY - active.y;
		applyFrame(active.kind === 'drag'
			? clampFor(current.mode, { ...active.startFrame, x: active.startFrame.x + dx, y: active.startFrame.y + dy })
			: resizeFor(current.mode, active.startFrame, dx, dy, active.edge));
	}

	function onPointerEnd(event: PointerEvent): void {
		const active = gesture;
		if (!active || active.pointerId !== event.pointerId) return;
		gesture = null;
		// A click that never moved must not pin the note or overwrite the frame remembered for the session.
		const start = active.startFrame;
		const moved = frame.x !== start.x || frame.y !== start.y || frame.width !== start.width || frame.height !== start.height;
		if (moved) {
			userPlaced = true;
			rememberNoteFrame(current.key, frame);
		}
		if (node.hasPointerCapture(event.pointerId)) node.releasePointerCapture(event.pointerId);
	}

	function onViewportChange(): void {
		if (current.enabled === false) return;
		applyFrame(clampFor(current.mode, frame));
	}

	function update(next: NoteFrameParams): void {
		const reset = next.key !== current.key || next.mode !== current.mode;
		current = { ...next };
		if (reset) userPlaced = false;
		syncHandles(current.enabled !== false);
		if (current.enabled === false) return;
		applyFrame(userPlaced ? clampFor(current.mode, frame) : initialFrame());
	}

	function destroy(): void {
		listeners.abort();
		for (const handle of handles) handle.remove();
		handles = [];
		gesture = null;
	}

	node.style.boxSizing = 'border-box';
	node.addEventListener('pointerdown', onPointerDown, { signal: listeners.signal });
	// A gesture can outlive the node's capture (or start without it), so move/up/cancel are window-level; the
	// `gesture.pointerId` guard drops pointer traffic from anywhere else on the page.
	window.addEventListener('pointermove', onPointerMove, { signal: listeners.signal });
	window.addEventListener('pointerup', onPointerEnd, { signal: listeners.signal });
	window.addEventListener('pointercancel', onPointerEnd, { signal: listeners.signal });
	node.addEventListener('lostpointercapture', onPointerEnd, { signal: listeners.signal });
	// Re-clamp (never persist) when the viewport or surface changes size.
	window.addEventListener('resize', onViewportChange, { signal: listeners.signal });
	window.addEventListener('orientationchange', onViewportChange, { signal: listeners.signal });

	syncHandles(current.enabled !== false);
	if (current.enabled !== false) applyFrame(initialFrame());

	return { update, destroy };
}
