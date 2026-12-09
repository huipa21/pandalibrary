export const GB = 1024 ** 3;

/** Administrator-tunable private shelf limits. `0` means unlimited for every field. */
export interface StorageLimits {
	version: number;
	max_books: number;
	max_files: number;
	max_bytes: number;
}

/** One account's private shelf usage; trashed books still occupy quota until emptied. */
export interface StorageUsage {
	books: number;
	files: number;
	bytes: number;
	trashed_books: number;
	trashed_files: number;
	trashed_bytes: number;
	staging_files: number;
	staging_bytes: number;
	total_files: number;
	total_bytes: number;
}

export interface StorageFormatUsage {
	format: string;
	files: number;
	bytes: number;
}

/**
 * A public or personal library in the site-wide report. Personal libraries never
 * expose titles or file names, only the owner's username and aggregate counts.
 */
export interface StorageLibraryUsage {
	id: number;
	name: string;
	kind: 'public' | 'personal';
	owner_id: number | null;
	owner_username: string | null;
	books: number;
	files: number;
	bytes: number;
	trashed_books: number;
	trashed_files: number;
	trashed_bytes: number;
	formats: StorageFormatUsage[];
}

export interface StorageHeapUsage {
	items: number;
	bytes: number;
}

export interface StoragePrivateHeapUsage {
	user_id: number;
	username: string;
	items: number;
	bytes: number;
}

export interface StorageTotals {
	libraries: number;
	books: number;
	files: number;
	bytes: number;
	physical_bytes: number;
	trashed_books: number;
	trashed_files: number;
	trashed_bytes: number;
	staging_files: number;
	staging_bytes: number;
}

export interface StorageDiskUsage {
	files: number;
	bytes: number;
}

export interface StorageReport {
	libraries: StorageLibraryUsage[];
	totals: StorageTotals;
	public_heap: StorageHeapUsage;
	private_heap: StoragePrivateHeapUsage[];
	disk: StorageDiskUsage | null;
}
