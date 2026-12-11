import { isHighlightStyle, tintFor, type MarkColor } from '../../annotations.js';
import { isNoteLocator, isPdfLocator, type Highlight, type HighlightStyle } from '../../types.js';
import type { NormalizedRect, PageLayerPainter } from '../types.js';
import { observeMarkTone, paintMarkColor } from './mark-paint.js';

export interface TextMark {
	id: string;
	page: number;
	rects: NormalizedRect[];
	color: MarkColor;
	style: HighlightStyle;
	createdAt: string;
	hasNote: boolean;
	/** A standalone comment anchor: only the comment marker paints. */
	note: boolean;
}

/** Live PDF marks of one file, oldest first, so that the newest mark is painted on top. */
export function textMarks(highlights: readonly Highlight[], fileId: number | null | undefined): TextMark[] {
	if (fileId === null || fileId === undefined) return [];
	return highlights
		.filter((row) => !row.deleted_at && row.book_file_id === fileId && isPdfLocator(row.locator) && row.locator.rects?.length)
		.map((row) => {
			const locator = row.locator as { page: number; rects: NormalizedRect[] };
			return {
				id: row.id,
				page: locator.page,
				rects: locator.rects,
				color: row.color,
				style: isHighlightStyle(row.style) ? row.style : 'highlight',
				createdAt: row.created_at,
				hasNote: row.body_md.trim() !== '' || !!row.asset_sha256,
				note: isNoteLocator(row.locator)
			} satisfies TextMark;
		})
		.sort((a, b) => a.createdAt.localeCompare(b.createdAt) || a.id.localeCompare(b.id));
}

function signature(mark: TextMark): string {
	return JSON.stringify([mark.page, mark.color, mark.style, mark.hasNote, mark.note, mark.createdAt, mark.rects]);
}

/** Pages whose marks differ between two paints; `previous` maps mark id → `page|signature`. */
export function changedPages(previous: ReadonlyMap<string, string>, marks: readonly TextMark[]): {
	pages: Set<number>;
	signatures: Map<string, string>;
} {
	const signatures = new Map<string, string>();
	const pages = new Set<number>();
	for (const mark of marks) {
		const next = `${mark.page}|${signature(mark)}`;
		signatures.set(mark.id, next);
		const before = previous.get(mark.id);
		if (before !== next) {
			pages.add(mark.page);
			if (before) pages.add(Number(before.slice(0, before.indexOf('|'))));
		}
	}
	for (const [id, before] of previous) {
		if (!signatures.has(id)) pages.add(Number(before.slice(0, before.indexOf('|'))));
	}
	return { pages, signatures };
}

const COMMENT_MARKER_SIZE = 22;
const COMMENT_MARKER_GAP = 4;

/** Comment marker box in percentages of the page, kept clear of the last rect and inside the page. */
function commentMarkerBox(last: NormalizedRect, width: number, height: number): { left: string; top: string } {
	const right = (last.x + last.width) * width;
	let x = right + COMMENT_MARKER_GAP;
	if (x + COMMENT_MARKER_SIZE > width) x = last.x * width - COMMENT_MARKER_GAP - COMMENT_MARKER_SIZE;
	x = Math.max(0, Math.min(x, width - COMMENT_MARKER_SIZE));
	const y = Math.max(0, Math.min(last.y * height + (last.height * height - COMMENT_MARKER_SIZE) / 2, height - COMMENT_MARKER_SIZE));
	return { left: `${(x / width) * 100}%`, top: `${(y / height) * 100}%` };
}

/** Replaces the engine's default `highlight` painter: fills, underlines, strikeouts and comment markers. */
export function textMarkPainter(
	marks: () => readonly TextMark[], commentLabel: () => string, viewport?: () => HTMLElement
): PageLayerPainter {
	const toneObserver = observeMarkTone(viewport);
	return {
		name: 'highlight',
		z: 3,
		paint({ page, layer, toCss, width, height }) {
			const tone = toneObserver.watch(layer);
			const label = commentLabel();
			const painted = document.createDocumentFragment();
			for (const mark of marks()) {
				if (mark.page !== page) continue;
				// A comment paints only its marker: the text keeps the page's own ink.
				const comment = mark.hasNote || mark.note;
				if (!comment) {
					for (const rect of mark.rects) {
						const element = document.createElement('span');
						element.className = 'reader-pdf-highlight';
						element.dataset.annotationId = mark.id;
						element.dataset.style = mark.style;
						const { left, top, width, height } = toCss(rect);
						element.setAttribute('style', `left:${left};top:${top};width:${width};height:${height}`);
						paintMarkColor(element, mark.color, mark.style, tone);
						painted.append(element);
					}
				}
				const last = mark.rects.at(-1);
				if (comment && last) {
					const marker = document.createElement('button');
					marker.type = 'button';
					marker.tabIndex = -1;
					marker.className = 'pv-mark-comment';
					marker.dataset.annotationId = mark.id;
					marker.setAttribute('aria-label', label);
					marker.title = label;
					const icon = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
					icon.setAttribute('viewBox', '0 0 16 16');
					icon.setAttribute('aria-hidden', 'true');
					const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
					path.setAttribute('d', 'M3 1.5h7l3 3v10H3z M10 1.5v3h3 M5 7h6 M5 10h6');
					path.setAttribute('fill', 'none');
					path.setAttribute('stroke', 'currentColor');
					path.setAttribute('stroke-linejoin', 'round');
					icon.append(path);
					marker.append(icon);
					const box = commentMarkerBox(last, width, height);
					marker.style.left = box.left;
					marker.style.top = box.top;
					// The marker carries the note's pastel tint, not the saturated mark ink, so it reads as the note card.
					marker.style.setProperty('--pv-mark', tintFor(mark.color));
					painted.append(marker);
				}
			}
			layer.append(painted);
		},
		dispose: toneObserver.dispose
	};
}
