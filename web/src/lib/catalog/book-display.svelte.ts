import {
	COVER_DEFAULTS_CACHE_KEY,
	coverDefaults,
	isCoverSize,
	loadCoverDefaults,
	normalizeCoverDefaults,
	parseCoverDefaults,
	SCREEN_CLASSES,
	setCoverDefaults,
	type CoverSize,
	type ScreenClass
} from './book-cover-defaults.svelte.js';

export interface BookDisplayPreferences {
	size: number;
	spacing: number;
}

export type CoverSizeOverrides = Partial<Record<ScreenClass, CoverSize>>;

const STORAGE_KEY = 'pandalibrary.book-display';
const STORAGE_VERSION = 2;
const DEFAULT_PREFERENCES: BookDisplayPreferences = { size: 208, spacing: 20 };

/** Ordered cover sizes offered by the library display control. */
export const BOOK_DISPLAY_PRESETS = [
	{ id: 'small', size: 120, spacing: 8 },
	{ id: 'medium', size: 160, spacing: 12 },
	{ id: 'big', size: 208, spacing: 20 },
	{ id: 'large', size: 240, spacing: 24 }
] as const;

export type BookDisplayPresetId = (typeof BOOK_DISPLAY_PRESETS)[number]['id'];
export type BookDisplayChoice = BookDisplayPresetId | 'auto';

export const bookDisplay = $state({ ...DEFAULT_PREFERENCES });

/** Reactive wrappers: Svelte cannot export a primitive state variable that is reassigned. */
export const screenClass = $state<{ value: ScreenClass }>({ value: initialScreenClass() });

/**
 * Manual sizes are remembered per screen class. A 27" desktop, a 14" laptop window and a
 * phone genuinely need different cover sizes, so a single stored value would leak across them.
 */
export const overrides = $state<{ value: CoverSizeOverrides }>({ value: {} });

function initialScreenClass(): ScreenClass {
	return typeof window === 'undefined' ? 'small_screen' : screenClassForWidth(window.innerWidth);
}

function storage(): Storage | null {
	try {
		return typeof window === 'undefined' ? null : window.localStorage;
	} catch {
		return null;
	}
}

export function screenClassForWidth(width: number): ScreenClass {
	if (width < 640) return 'phone';
	if (width < 1024) return 'tablet';
	if (width < 1280) return 'small_screen';
	return 'large_screen';
}

function parseCoverSize(value: unknown): CoverSize {
	if (!isCoverSize(value)) throw new Error('Invalid saved book display settings');
	return { size: value.size, spacing: value.spacing };
}

/**
 * Reads both the current per-screen-class shape and the legacy single override. A legacy
 * value is scoped to the screen class of the window that saved it, which is the closest
 * available guess; callers persist the migrated shape so it only happens once.
 */
function parseStoredPreferences(value: unknown): { overrides: CoverSizeOverrides; migrated: boolean } {
	if (typeof value !== 'object' || value === null || Array.isArray(value)) {
		throw new Error('Invalid saved book display settings');
	}
	const candidate = value as Record<string, unknown>;
	if (candidate.version === STORAGE_VERSION) {
		const stored = candidate.overrides;
		if (typeof stored !== 'object' || stored === null || Array.isArray(stored)) {
			throw new Error('Invalid saved book display settings');
		}
		const parsed: CoverSizeOverrides = {};
		for (const screen of SCREEN_CLASSES) {
			const entry = (stored as Record<string, unknown>)[screen];
			if (entry === undefined) continue;
			parsed[screen] = parseCoverSize(entry);
		}
		return { overrides: parsed, migrated: false };
	}
	if ('version' in candidate) throw new Error('Invalid saved book display settings');
	return { overrides: { [screenClass.value]: parseCoverSize(candidate) }, migrated: true };
}

function serializeOverrides(): string {
	return JSON.stringify({ version: STORAGE_VERSION, overrides: overrides.value });
}

function hasOverrides(): boolean {
	return Object.values(overrides.value).some((value) => value !== undefined);
}

function persistOverrides(): void {
	try {
		if (!hasOverrides()) storage()?.removeItem(STORAGE_KEY);
		else storage()?.setItem(STORAGE_KEY, serializeOverrides());
	} catch (error) {
		console.error('Could not save book display settings', error);
	}
}

function syncBookDisplay(): void {
	const effective = overrides.value[screenClass.value] ?? coverDefaults[screenClass.value];
	bookDisplay.size = effective.size;
	bookDisplay.spacing = effective.spacing;
}

/** Auto uses the screen-class defaults; a saved override selects a preset or reports custom. */
export function currentBookDisplayChoice(): BookDisplayChoice | 'custom' {
	const current = overrides.value[screenClass.value];
	if (!current) return 'auto';
	const preset = BOOK_DISPLAY_PRESETS.find(
		(candidate) => candidate.size === current.size && candidate.spacing === current.spacing
	);
	return preset?.id ?? 'custom';
}

export function applyBookDisplayChoice(choice: BookDisplayChoice): void {
	if (choice === 'auto') resetBookDisplay();
	else applyBookDisplayPreset(choice);
}

/** Clears only the current screen class so other screen sizes keep their own size. */
export function resetBookDisplay(): void {
	const next = { ...overrides.value };
	delete next[screenClass.value];
	overrides.value = next;
	syncBookDisplay();
	persistOverrides();
}

export function initializeBookDisplay(): () => void {
	if (typeof window === 'undefined') return () => {};
	screenClass.value = screenClassForWidth(window.innerWidth);
	try {
		const stored = storage()?.getItem(STORAGE_KEY);
		if (stored === null || stored === undefined) {
			overrides.value = {};
		} else {
			const parsed = parseStoredPreferences(JSON.parse(stored));
			overrides.value = parsed.overrides;
			if (parsed.migrated) persistOverrides();
		}
	} catch (error) {
		console.error('Could not restore book display settings', error);
		overrides.value = {};
	}
	syncBookDisplay();

	const syncResize = () => {
		screenClass.value = screenClassForWidth(window.innerWidth);
		syncBookDisplay();
	};
	const syncStorage = (event: StorageEvent) => {
		if (event.key === STORAGE_KEY) {
			try {
				if (event.newValue === null || event.newValue === undefined) {
					overrides.value = {};
				} else {
					overrides.value = parseStoredPreferences(JSON.parse(event.newValue)).overrides;
				}
			} catch (error) {
				console.error('Could not restore book display settings', error);
				overrides.value = {};
			}
			syncBookDisplay();
			return;
		}
		if (event.key !== COVER_DEFAULTS_CACHE_KEY) return;
		let candidate: unknown = null;
		try {
			candidate = event.newValue === null ? null : JSON.parse(event.newValue);
		} catch (error) {
			console.error('Could not restore cover defaults', error);
		}
		try {
			setCoverDefaults(parseCoverDefaults(candidate));
		} catch (error) {
			console.error('Could not restore cover defaults', error);
			setCoverDefaults(normalizeCoverDefaults(candidate));
		}
		syncBookDisplay();
	};
	window.addEventListener('resize', syncResize);
	window.addEventListener('storage', syncStorage);
	const stopSync = $effect.root(() => {
		$effect(() => {
			syncBookDisplay();
		});
	});
	void loadCoverDefaults().then(syncBookDisplay);
	return () => {
		stopSync();
		window.removeEventListener('resize', syncResize);
		window.removeEventListener('storage', syncStorage);
	};
}

/** Stores a manual size for the current screen class only. */
export function updateBookDisplay(update: Partial<BookDisplayPreferences>): void {
	const next = parseCoverSize({
		size: update.size ?? bookDisplay.size,
		spacing: update.spacing ?? bookDisplay.spacing
	});
	overrides.value = { ...overrides.value, [screenClass.value]: next };
	syncBookDisplay();
	persistOverrides();
}

export function applyBookDisplayPreset(id: BookDisplayPresetId): void {
	const preset = BOOK_DISPLAY_PRESETS.find((candidate) => candidate.id === id);
	if (preset) updateBookDisplay({ size: preset.size, spacing: preset.spacing });
}

/** Inline CSS variables sizing and spacing covers inside a `book-grid` container. */
export function bookGridStyle(): string {
	return `--book-cover-size: ${bookDisplay.size}px; --book-cover-spacing: ${bookDisplay.spacing}px`;
}
