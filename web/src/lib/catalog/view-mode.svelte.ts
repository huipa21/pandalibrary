/**
 * Global grid/list view mode shared by every catalog surface that lists books: the global
 * search results (`/search`), the catalog browser (`/books`), a library (`/library/[id]`),
 * a shelf (`/shelves/[id]`), the unshelved shelf (`/shelves/system/unshelved`), entity detail
 * pages (author, series, tag), and the `/libraries` and `/shelves` indexes.
 *
 * Wordbooks and the Default Bookheap deliberately keep their own localStorage keys and must
 * NOT be migrated into this store: they are separate surfaces whose presentation is chosen
 * independently of the catalog.
 */
export type ViewMode = 'grid' | 'list';

const STORAGE_KEY = 'pandalibrary.view';
const LEGACY_KEY = 'pandalibrary.books.view';
const DEFAULT_MODE: ViewMode = 'grid';

/** The one grid/list choice shared by all catalog surfaces listed in the module documentation. */
export const viewMode = $state<{ mode: ViewMode }>({ mode: DEFAULT_MODE });

function parseViewMode(value: unknown): ViewMode | null {
	return value === 'grid' || value === 'list' ? value : null;
}

function applyMode(mode: ViewMode): void {
	viewMode.mode = mode;
}

function readStoredMode(key: string): ViewMode | null {
	try {
		return parseViewMode(window.localStorage.getItem(key));
	} catch {
		return null;
	}
}

/**
 * Raw presence probe for the migration gate: a stored-but-unparseable value still counts as
 * present, so migration never clobbers a newer key that holds garbage. Unreadable storage
 * counts as present too, which leaves the new key alone instead of guessing.
 */
function isModeKeyAbsent(): boolean {
	try {
		return window.localStorage.getItem(STORAGE_KEY) === null;
	} catch {
		return false;
	}
}

/**
 * Restores the shared view mode from storage on startup and keeps it in sync across tabs.
 * Returns a cleanup removing the cross-tab listener.
 */
export function initializeViewMode(): () => void {
	if (typeof window === 'undefined') return () => {};

	const stored = readStoredMode(STORAGE_KEY);
	if (stored !== null) {
		applyMode(stored);
	} else if (isModeKeyAbsent()) {
		// One-way migration from the key `/books` used to own, gated on raw presence so an
		// invalid new value is kept rather than overwritten: read the legacy key, then seed the
		// new one without ever deleting or rewriting the legacy entry.
		const legacy = readStoredMode(LEGACY_KEY);
		if (legacy !== null) {
			applyMode(legacy);
			try {
				window.localStorage.setItem(STORAGE_KEY, legacy);
			} catch {
			}
		}
	}

	const syncMode = (event: StorageEvent) => {
		// Legacy-key events are ignored on purpose: migration runs once at init, so a stale old
		// tab that still writes the legacy key must not flip memory without updating the new key.
		if (event.key !== STORAGE_KEY) return;
		const next = parseViewMode(event.newValue);
		if (next === null || next === viewMode.mode) return;
		applyMode(next);
	};
	window.addEventListener('storage', syncMode);
	return () => window.removeEventListener('storage', syncMode);
}

export function setViewMode(next: ViewMode): void {
	if (parseViewMode(next) === null) return;
	applyMode(next);
	try {
		window.localStorage.setItem(STORAGE_KEY, next);
	} catch {
	}
}
