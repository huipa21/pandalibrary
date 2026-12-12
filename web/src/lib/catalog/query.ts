import { READ_STATUSES, type ReadStatus } from '#lib/bookview/user-book.js';
import { DEFAULT_PAGE_SIZE } from './api.js';
import type { BookFilters, BookSort } from './types.js';

const FILTER_KEYS = ['author_id', 'series_id', 'tag_id'] as const;
type FilterKey = (typeof FILTER_KEYS)[number];

export interface SearchParamsReader {
	get(name: string): string | null;
}

function positiveID(value: string | null): number | undefined {
	if (!value || !/^[1-9]\d*$/.test(value)) return undefined;
	const id = Number(value);
	return Number.isSafeInteger(id) ? id : undefined;
}

export function selectedSort(params: SearchParamsReader, seriesID?: number): BookSort {
	const value = params.get('sort');
	if (value === 'title_desc' || value === 'added' || value === 'read') return value;
	if (value === 'series' && seriesID !== undefined) return value;
	return 'title';
}

/**
 * Library and All Books views accept author/series/tag filters from the URL. Entity pages fix one
 * of those filters in their scope, so their URL filters are ignored.
 */
export function allowsCatalogFilters(scope: BookFilters): boolean {
	return FILTER_KEYS.every((key) => scope[key] === undefined);
}

/** Valid reading statuses from a comma-separated URL value, deduplicated in canonical order. */
export function readingStatuses(value: string | null | undefined): ReadStatus[] {
	if (!value) return [];
	const selected = new Set(value.split(','));
	return READ_STATUSES.filter((status) => selected.has(status));
}

/** Canonical comma-separated reading statuses; unknown or repeated values collapse away. */
export function normalizeReadingStatus(value: string | null | undefined): string {
	return readingStatuses(value).join(',');
}

export function bookFiltersFromSearch(
	scope: BookFilters,
	params: SearchParamsReader
): BookFilters {
	const filters: { -readonly [K in keyof BookFilters]: BookFilters[K] } = { ...scope };
	if (allowsCatalogFilters(scope)) {
		for (const key of FILTER_KEYS) {
			const id = positiveID(params.get(key));
			if (id !== undefined) filters[key] = id;
		}
		const readingStatus = normalizeReadingStatus(params.get('reading_status'));
		if (readingStatus) filters.reading_status = readingStatus;
	}
	return filters;
}

export function setCatalogFilter(
	current: URLSearchParams,
	key: FilterKey | 'sort' | 'reading_status',
	value: string
): URLSearchParams {
	const updated = new URLSearchParams(current);
	if (value) updated.set(key, value);
	else updated.delete(key);

	if (key === 'series_id' && !value && updated.get('sort') === 'series') {
		updated.delete('sort');
	}
	if (key === 'sort' && value === 'title') updated.delete('sort');

	updated.delete('cursor');
	return updated;
}

export function hasNextPage(nextCursor: string | null): boolean {
	return nextCursor !== null;
}

export function bookPageOptions(cursor?: string | null) {
	return { cursor, limit: DEFAULT_PAGE_SIZE };
}
