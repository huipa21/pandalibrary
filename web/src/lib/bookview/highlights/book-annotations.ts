import type { AnnotationEntry } from '#lib/notes/types.js';
import { foldText, type AnnotationType, type MarkSort } from './highlights-model.js';

export type BookAnnotation = AnnotationEntry & { position: number };

/**
 * Filter types of a mark entry: a body-carrying row counts as a comment, otherwise its style.
 * Any other entry kind contributes no type, so it is dropped whenever a Types checkbox is ticked.
 */
export function entryFilterTypes(entry: BookAnnotation): readonly AnnotationType[] {
	switch (entry.kind) {
		case 'comment':
		case 'note': return ['comment'];
		case 'highlight':
		case 'underline':
		case 'strikeout': return [entry.kind];
		default: return [];
	}
}

export function filterBookAnnotations(
	entries: readonly BookAnnotation[],
	options: { query: string; types?: ReadonlySet<AnnotationType>; sort: MarkSort }
): BookAnnotation[] {
	const query = foldText(options.query);
	return entries.filter((entry) =>
		(!options.types?.size || entryFilterTypes(entry).some((type) => options.types!.has(type))) &&
		foldText(entry.content).includes(query)
	).sort((a, b) => options.sort === 'reading'
		? a.position - b.position || a.created_at.localeCompare(b.created_at) || a.id.localeCompare(b.id)
		: (options.sort === 'newest' ? -1 : 1) * (a.created_at.localeCompare(b.created_at) || a.id.localeCompare(b.id)));
}
