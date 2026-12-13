import type { MetadataDraft } from './editor.js';

/** Key bibliographic fields tracked by the metadata completeness score. */
export const HEALTH_FIELDS = [
	'title',
	'authors',
	'description',
	'cover',
	'language',
	'publisher',
	'published_date',
	'page_count',
	'series',
	'genres',
	'tags',
	'isbn'
] as const;

export type HealthField = (typeof HEALTH_FIELDS)[number];

export interface MetadataHealth {
	filled: number;
	total: number;
	missing: HealthField[];
}

function present(value: string): boolean {
	return value.trim() !== '';
}

export function healthFieldFilled(draft: MetadataDraft, field: HealthField, hasCover: boolean): boolean {
	switch (field) {
		case 'title': return present(draft.title);
		case 'authors': return draft.authors.some((person) => present(person.name));
		case 'description': return present(draft.description);
		case 'cover': return hasCover;
		case 'language': return present(draft.language);
		case 'publisher': return present(draft.publisher);
		case 'published_date': return present(draft.published_date);
		case 'page_count': return present(draft.page_count);
		case 'series': return present(draft.series.name);
		case 'genres': return draft.genres.length > 0;
		case 'tags': return draft.tags.length > 0;
		case 'isbn':
			return draft.identifiers.some((identifier) =>
				(identifier.scheme === 'isbn10' || identifier.scheme === 'isbn13') && present(identifier.value));
	}
}

export function metadataHealth(draft: MetadataDraft, hasCover: boolean): MetadataHealth {
	const missing = HEALTH_FIELDS.filter((field) => !healthFieldFilled(draft, field, hasCover));
	return { filled: HEALTH_FIELDS.length - missing.length, total: HEALTH_FIELDS.length, missing };
}
