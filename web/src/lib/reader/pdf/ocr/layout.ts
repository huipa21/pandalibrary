import type { NormalizedPoint, NormalizedRect } from '../types.js';
import type { OcrPage } from './types.js';
import { joinOcrWords } from './words.js';

export type FlowColumn = 'left' | 'right' | 'span' | 'boilerplate';
export type FlowSpanKind = 'title' | 'table' | 'figure' | 'other';

export interface FlowWord {
	text: string;
	box: NormalizedRect;
	line: number;
	column: FlowColumn;
	span: number | null;
	order: number;
	selectable: boolean;
}

export interface FlowLine {
	index: number;
	text: string;
	box: NormalizedRect;
	words: FlowWord[];
	column: FlowColumn;
	span: number | null;
	order: number;
}

export interface FlowSpan {
	id: number;
	kind: FlowSpanKind;
	box: NormalizedRect;
	lines: FlowLine[];
	selectable: boolean;
	visual: boolean;
}

export interface FlowGutter {
	x0: number;
	x1: number;
	mid: number;
	confidence: number;
}

export interface FlowLayout {
	page: number;
	gutter: FlowGutter | null;
	lines: FlowLine[];
	words: FlowWord[];
	spans: FlowSpan[];
	fallback: boolean;
}

export interface FlowRange {
	words: FlowWord[];
	rects: NormalizedRect[];
	text: string;
}

function unionRect(rects: readonly NormalizedRect[]): NormalizedRect {
	const left = Math.min(...rects.map((rect) => rect.x));
	const top = Math.min(...rects.map((rect) => rect.y));
	const right = Math.max(...rects.map((rect) => rect.x + rect.width));
	const bottom = Math.max(...rects.map((rect) => rect.y + rect.height));
	return { x: left, y: top, width: right - left, height: bottom - top };
}

function overlaps(a: NormalizedRect, b: NormalizedRect): number {
	const width = Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x));
	const height = Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));
	return width * height;
}

function area(rect: NormalizedRect): number {
	return rect.width * rect.height;
}

function centerY(rect: NormalizedRect): number {
	return rect.y + rect.height / 2;
}

function centerX(rect: NormalizedRect): number {
	return rect.x + rect.width / 2;
}

function lineBox(line: FlowLine): NormalizedRect {
	return line.words.length ? unionRect(line.words.map((word) => word.box)) : line.box;
}

function byPosition(a: FlowLine, b: FlowLine): number {
	return a.box.y - b.box.y || a.box.x - b.box.x;
}

function isCaption(text: string): boolean {
	return /^(?:figure|fig\.?|table|plate|图|表)/iu.test(text.trim());
}

function captionKind(text: string): FlowSpanKind | null {
	const value = text.trim();
	if (/^(?:figure|fig\.?|plate|图)/iu.test(value)) return 'figure';
	if (/^(?:table|表)/iu.test(value)) return 'table';
	return null;
}

/**
 * Builds the logical reading model for a scanned page from OCR boxes.
 *
 * Body columns are read left then right within each horizontal slice between atomic
 * spans. A span is any full-width title, table, figure/caption, or visual block.
 */
export function buildFlowLayout(page: OcrPage, pageNumber = 0): FlowLayout {
	const lines: FlowLine[] = page.lines.flatMap((source, index) => {
		const sourceWords = source.words
			.filter((word) => word.text.trim() && word.box.width > 0 && word.box.height > 0)
			.map((word) => ({ ...word, text: word.text.trim() }));
		const words = sourceWords.length ? sourceWords : [{
			text: source.text.trim(),
			box: source.box,
			conf: 0
		}].filter((word) => word.text && word.box.width > 0 && word.box.height > 0);
		if (!words.length) return [];
		words.sort((a, b) => a.box.x - b.box.x || a.box.y - b.box.y);
		const line: FlowLine = {
			index,
			text: source.text.trim() || joinOcrWords(words),
			box: source.box.width > 0 && source.box.height > 0 ? source.box : unionRect(words.map((word) => word.box)),
			words: words.map((word) => ({
				text: word.text,
				box: word.box,
				line: index,
				column: 'span',
				span: null,
				order: -1,
				selectable: true
			})),
			column: 'span',
			span: null,
			order: -1
		};
		line.box = lineBox(line);
		return [line];
	});

	const spans: FlowSpan[] = [];
	const claimed = new Set<FlowLine>();
	for (const visual of page.visual ?? []) {
		const inside = lines.filter((line) => !claimed.has(line) && (
			overlaps(line.box, visual.box) > area(line.box) * 0.35 ||
			(line.box.x >= visual.box.x && line.box.x + line.box.width <= visual.box.x + visual.box.width &&
				line.box.y >= visual.box.y && line.box.y + line.box.height <= visual.box.y + visual.box.height)
		));
		const id = spans.length;
		const span: FlowSpan = {
			id,
			kind: visual.kind,
			box: visual.box,
			lines: inside,
			// Figure labels are not prose. Table cells are copyable.
			selectable: visual.kind === 'table',
			visual: true
		};
		for (const line of inside) {
			claimed.add(line);
			line.column = 'span';
			line.span = id;
			for (const word of line.words) {
				word.column = 'span';
				word.span = id;
				word.selectable = span.selectable;
			}
		}
		spans.push(span);
	}

	const unclaimed = lines.filter((line) => !claimed.has(line));
	const gutter = detectGutter(unclaimed);
	const fallbackGutter: FlowGutter = gutter ?? { x0: 0.49, x1: 0.51, mid: 0.5, confidence: 0 };
	let fallback = !gutter;
	const bodyCandidates = unclaimed.filter((line) =>
		!crosses(line.box, fallbackGutter.mid) && line.box.width < 0.7
	);
	const bodyTop = bodyCandidates.length ? Math.min(...bodyCandidates.map((line) => line.box.y)) : 0;

	const spanGroups: FlowLine[][] = [];
	for (const line of [...unclaimed].sort(byPosition)) {
		const crossing = crosses(line.box, fallbackGutter.mid);
		const wide = line.box.width > 0.68;
		const top = line.box.y < bodyTop && line.box.width > 0.28;
		const caption = isCaption(line.text) && (crossing || line.box.width > 0.5);
		if (!crossing && !wide && !top && !caption) continue;

		const previous = spanGroups.at(-1)?.at(-1);
		const group = previous && line.box.y <= previous.box.y + previous.box.height + Math.max(0.015, previous.box.height * 1.4)
			? spanGroups.at(-1)!
			: null;
		if (group) group.push(line);
		else spanGroups.push([line]);
	}

	for (const group of spanGroups) {
		const text = group.map((line) => line.text).join(' ');
		const kind = captionKind(text) ?? (group.every((line) => line.box.y < bodyTop) ? 'title' : 'other');
		const id = spans.length;
		const span: FlowSpan = {
			id,
			kind,
			box: unionRect(group.map((line) => line.box)),
			lines: group,
			selectable: true,
			visual: false
		};
		for (const line of group) {
			claimed.add(line);
			line.column = 'span';
			line.span = id;
			for (const word of line.words) {
				word.column = 'span';
				word.span = id;
			}
		}
		spans.push(span);
	}

	const body = unclaimed.filter((line) => !claimed.has(line));
	for (const line of body) {
		line.column = centerX(line.box) < fallbackGutter.mid ? 'left' : 'right';
		if (crosses(line.box, fallbackGutter.mid)) fallback = true;
		for (const word of line.words) word.column = line.column;
	}

	spans.sort((a, b) => centerY(a.box) - centerY(b.box));
	for (const [index, span] of spans.entries()) {
		span.id = index;
		for (const line of span.lines) {
			line.span = index;
			for (const word of line.words) word.span = index;
		}
	}

	for (const line of body) {
		for (const span of spans) {
			if (overlaps(line.box, span.box) > area(line.box) * 0.15) fallback = true;
		}
	}

	const ordered: FlowLine[] = [];
	let order = 0;
	const append = (line: FlowLine) => {
		line.order = order;
		for (const word of [...line.words].sort((a, b) => a.box.x - b.box.x || a.box.y - b.box.y)) {
			word.order = order++;
		}
		ordered.push(line);
	};
	const appendSpan = (span: FlowSpan) => {
		for (const line of [...span.lines].sort(byPosition)) append(line);
	};
	const regionOf = (line: FlowLine) => spans.filter((span) => centerY(span.box) < centerY(line.box)).length;
	for (let region = 0; region <= spans.length; region++) {
		const left = body.filter((line) => regionOf(line) === region && line.column === 'left').sort(byPosition);
		const right = body.filter((line) => regionOf(line) === region && line.column === 'right').sort(byPosition);
		for (const line of [...left, ...right]) append(line);
		if (region < spans.length) appendSpan(spans[region]);
	}

	return {
		page: pageNumber,
		gutter,
		lines: ordered,
		words: ordered.flatMap((line) => line.words).sort((a, b) => a.order - b.order),
		spans,
		fallback
	};
}

function crosses(rect: NormalizedRect, x: number): boolean {
	return rect.x < x && rect.x + rect.width > x;
}

function detectGutter(lines: readonly FlowLine[]): FlowGutter | null {
	if (lines.length < 4) return null;
	const bins = 200;
	const occupancy = new Uint16Array(bins);
	for (const line of lines) {
		if (line.box.width > 0.74) continue;
		const start = Math.max(0, Math.floor(line.box.x * bins));
		const end = Math.min(bins, Math.ceil((line.box.x + line.box.width) * bins));
		for (let index = start; index < end; index++) occupancy[index]++;
	}
	let best: { x0: number; x1: number; score: number } | null = null;
	let runStart = -1;
	for (let index = 50; index <= 150; index++) {
		const open = occupancy[index] <= 1;
		if (open && runStart < 0) runStart = index;
		if ((!open || index === 150) && runStart >= 0) {
			const end = open ? index + 1 : index;
			const x0 = runStart / bins;
			const x1 = end / bins;
			const left = lines.filter((line) => line.box.x + line.box.width <= x0).length;
			const right = lines.filter((line) => line.box.x >= x1).length;
			const gap = x1 - x0;
			if (left >= 2 && right >= 2 && gap >= 0.012) {
				const balance = Math.min(left, right) / Math.max(left, right);
				const center = 1 - Math.abs((x0 + x1) / 2 - 0.5) * 2;
				const score = gap * 100 + balance * 2 + center;
				if (!best || score > best.score) best = { x0, x1, score };
			}
			runStart = -1;
		}
	}
	if (!best) return null;
	return { x0: best.x0, x1: best.x1, mid: (best.x0 + best.x1) / 2, confidence: Math.min(1, best.score / 10) };
}

/** Nearest selectable OCR word to a normalized page point. */
export function nearestFlowWord(layout: FlowLayout, point: NormalizedPoint, tolerance = 0.045): FlowWord | null {
	let best: FlowWord | null = null;
	let bestDistance = tolerance;
	for (const word of layout.words) {
		if (!word.selectable) continue;
		const dx = point.x < word.box.x ? word.box.x - point.x
			: point.x > word.box.x + word.box.width ? point.x - word.box.x - word.box.width : 0;
		const dy = point.y < word.box.y ? word.box.y - point.y
			: point.y > word.box.y + word.box.height ? point.y - word.box.y - word.box.height : 0;
		const distance = Math.hypot(dx, dy);
		if (distance < bestDistance) {
			bestDistance = distance;
			best = word;
		}
	}
	return best;
}

function isBody(word: FlowWord): boolean {
	return word.column === 'left' || word.column === 'right';
}

/** Applies the two-column flow selection rules to a word range. */
export function selectFlowWords(
	layout: FlowLayout,
	anchor: FlowWord,
	focus: FlowWord,
	rectangle?: NormalizedRect
): FlowWord[] {
	if (rectangle) {
		return layout.words.filter((word) =>
			word.selectable && overlaps(word.box, rectangle) > 0
		).sort((a, b) => a.order - b.order);
	}
	const low = Math.min(anchor.order, focus.order);
	const high = Math.max(anchor.order, focus.order);
	let words = layout.words.filter((word) => word.selectable && word.order >= low && word.order <= high);
	if (isBody(anchor) && isBody(focus) && anchor.column === focus.column) {
		words = words.filter((word) => word.column === anchor.column);
	} else if (isBody(anchor) && !isBody(focus)) {
		words = words.filter((word) => !isBody(word) || word.column === anchor.column);
	} else if (!isBody(anchor) && isBody(focus)) {
		words = words.filter((word) => !isBody(word) || word.column === focus.column);
	}
	return words.sort((a, b) => a.order - b.order);
}

/** Text and per-line normalized rects for the selected words. */
export function flowRange(words: readonly FlowWord[]): FlowRange {
	const byLine = new Map<number, FlowWord[]>();
	for (const word of words) {
		const line = byLine.get(word.line) ?? [];
		line.push(word);
		byLine.set(word.line, line);
	}
	const groups = [...byLine.values()].sort((a, b) =>
		Math.min(...a.map((word) => word.order)) - Math.min(...b.map((word) => word.order)));
	const rects = groups.map((group) => unionRect(group.map((word) => word.box)));
	const text = groups.map((group) => joinOcrWords([...group].sort((a, b) => a.order - b.order))).filter(Boolean).join('\n');
	return { words: [...words], rects, text };
}


const layouts = new WeakMap<HTMLElement, FlowLayout>();

export function registerFlowLayout(layer: HTMLElement, layout: FlowLayout): void {
	layouts.set(layer, layout);
}

export function getFlowLayout(layer: HTMLElement): FlowLayout | null {
	return layouts.get(layer) ?? null;
}
