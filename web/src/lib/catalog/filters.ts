import type { ReadStatus } from '#lib/bookview/user-book.js';
import type { CatalogEntity } from './types.js';

/** Filters the catalog toolbar exposes; sort and view stay in the toolbar row. */
export type CatalogFilterKey = 'author_id' | 'series_id' | 'tag_id' | 'reading_status';

/**
 * One removable chip. Entity filters carry the resolved display name; reading status records the
 * value the URL keeps after that single status is removed, because statuses share one parameter.
 */
export type CatalogFilterChip =
	| { key: 'author_id' | 'series_id' | 'tag_id'; name: string }
	| { key: 'reading_status'; next: string; status: ReadStatus };

interface ChipInput {
	authors: readonly CatalogEntity[];
	series: readonly CatalogEntity[];
	tags: readonly CatalogEntity[];
	author: string;
	seriesFilter: string;
	tag: string;
	statuses: readonly ReadStatus[];
}

function entityName(entities: readonly CatalogEntity[], id: string): string {
	return entities.find((entity) => String(entity.id) === id)?.name ?? id;
}

/** Active filters in a stable order: author, series, tag, then reading status in canonical order. */
export function catalogFilterChips(input: ChipInput): CatalogFilterChip[] {
	const chips: CatalogFilterChip[] = [];
	if (input.author) chips.push({ key: 'author_id', name: entityName(input.authors, input.author) });
	if (input.seriesFilter) chips.push({ key: 'series_id', name: entityName(input.series, input.seriesFilter) });
	if (input.tag) chips.push({ key: 'tag_id', name: entityName(input.tags, input.tag) });
	for (const status of input.statuses) {
		const next = input.statuses.filter((other) => other !== status).join(',');
		chips.push({ key: 'reading_status', next, status });
	}
	return chips;
}
