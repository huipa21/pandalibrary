export interface Page<T> {
	readonly items: T[];
	readonly next_cursor: string | null;
}

export interface Library {
	readonly id: number;
	readonly icon?: string | null;
	readonly name: string;
	readonly slug: string;
	readonly visible_book_count: number;
	readonly created_at: string;
	readonly updated_at: string;
	/** Library kind reported by the viewer-scoped DTO; `personal` marks a private shelf. */
	readonly kind?: string;
	readonly personal?: boolean;
}

export interface Author {
	readonly id: number;
	readonly name: string;
	readonly role: string;
	readonly position: number;
}

export interface Series {
	readonly id: number;
	readonly name: string;
	readonly index: number | null;
	readonly total: number | null;
}

export interface Tag {
	readonly id: number;
	readonly name: string;
}

export const CONTENT_RATINGS = ['everyone', 'teen', 'mature', 'adult'] as const;
export type ContentRating = (typeof CONTENT_RATINGS)[number];

/** A metadata provider's community rating normalized to a 0–5 scale. */
export interface ProviderRating {
	readonly provider: string;
	readonly rating: number | null;
	readonly count: number | null;
}

export interface Identifier {
	readonly scheme: string;
	readonly value: string;
}

export interface BookFile {
	readonly id: number;
	readonly format: string;
	readonly size_bytes: number;
	readonly download_url: string;
	/** Base name of the uploaded file; never contains a directory path. */
	readonly original_filename: string;
	/** RFC3339 UTC time the file was added. */
	readonly created_at: string;
	/** Whether an admin chose this file as the book's default. Absent on books saved offline before it existed. */
	readonly is_default?: boolean;
	/** PDF pages with no visible content; absent for other formats and older imports. */
	readonly blank_page_count?: number | null;
}

export interface FieldSource {
	readonly field: string;
	readonly source: string;
	readonly source_ref: string | null;
	readonly chosen_by: number | null;
	readonly chosen_at: string;
}

export interface Book {
	readonly id: number;
	readonly library_id: number;
	readonly owner_id: number | null;
	readonly visibility: 'public' | 'private' | 'library';
	readonly can_manage_visibility: boolean;
	/** Viewer capabilities resolved by the book detail endpoint. */
	readonly can_edit?: boolean;
	readonly can_delete?: boolean;
	readonly can_move?: boolean;
	readonly can_hide?: boolean;
	/** Whether the viewer hid this personal-shelf book. */
	readonly hidden?: boolean;
	/** An administrator archived or tombstoned the book: metadata stays readable, its content does not. */
	readonly unavailable?: boolean;
	readonly title: string;
	readonly sort_title: string;
	readonly subtitle: string | null;
	/** Original-language title; absent on books cached offline before it existed. */
	readonly original_title?: string | null;
	readonly description: string | null;
	readonly language: string | null;
	readonly publisher: string | null;
	readonly published_date: string | null;
	readonly page_count: number | null;
	readonly cover_url: string | null;
	readonly cover_source: string | null;
	readonly authors: Author[];
	readonly series: Series | null;
	readonly tags: Tag[];
	readonly genres: string[];
	readonly moods: string[];
	/** Minimum reader age in years (0–21). */
	readonly age_rating: number | null;
	readonly content_rating: ContentRating | null;
	readonly ratings: ProviderRating[];
	readonly identifiers: Identifier[];
	readonly files: BookFile[];
	readonly field_sources: FieldSource[];
	readonly created_at: string;
	readonly updated_at: string;
}

export interface CatalogEntity {
	readonly id: number;
	readonly name: string;
	readonly description?: string | null;
	readonly visible_book_count: number;
}

export type EntityKind = 'authors' | 'series' | 'tags';
export type BookSort = 'title' | 'title_desc' | 'added' | 'read' | 'series';
export type BulkAction = 'move-library' | 'delete-library' | 'archive-library' | 'move-collection' | 'remove-collection' | 'hide';

/** Viewer capabilities the library page derives from the library DTO for book browsing. */
export interface LibraryBookPermissions {
	readonly canSelect: boolean;
	readonly canEdit: boolean;
	readonly canDelete: boolean;
	readonly canMove: boolean;
	readonly canUpload: boolean;
	/** Hiding is only available on the viewer's own personal shelf. */
	readonly canHide: boolean;
}

export interface BookFilters {
	readonly library_id?: number;
	readonly author_id?: number;
	readonly series_id?: number;
	readonly tag_id?: number;
	/** Canonical comma-separated reading statuses; filters the viewer's own reading data. */
	readonly reading_status?: string;
	/** Only valid for the viewer's own personal library while it is unlocked. */
	readonly include_hidden?: boolean;
}
