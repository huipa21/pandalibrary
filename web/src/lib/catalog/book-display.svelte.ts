import {
	COVER_DEFAULTS_CACHE_KEY,
	coverDefaults,
	loadCoverDefaults,
	normalizeCoverDefaults,
	parseCoverDefaults,
	setCoverDefaults,
	type CoverSize,
	type ScreenClass
} from './book-cover-defaults.svelte.js';

export interface BookDisplayPreferences {
	size: number;
	spacing: number;
}

const STORAGE_KEY = 'pandalibrary.book-display';
const DEFAULT_PREFERENCES: BookDisplayPreferences = { size: 208, spacing: 20 };

/** Ordered cover sizes cycled from the library display control. */
export const BOOK_DISPLAY_PRESETS = [
	{ id: 'small', size: 120, spacing: 8 },
	{ id: 'medium', size: 160, spacing: 12 },
	{ id: 'big', size: 208, spacing: 20 },
	{ id: 'large', size: 240, spacing: 24 }
] as const;

export type BookDisplayPresetId = (typeof BOOK_DISPLAY_PRESETS)[number]['id'];
export type BookDisplayChoice = BookDisplayPresetId | 'auto';

/** Five-state cycle used by the cover-size control; auto follows the screen class defaults. */
export const BOOK_DISPLAY_CYCLE = ['small', 'medium', 'big', 'large', 'auto'] as const;

export const bookDisplay = $state({ ...DEFAULT_PREFERENCES });

/** Reactive wrappers: Svelte cannot export a primitive state variable that is reassigned. */
export const screenClass = $state<{ value: ScreenClass }>({ value: initialScreenClass() });
export const override = $state<{ value: CoverSize | null }>({ value: null });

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

function parsePreferences(value: unknown): BookDisplayPreferences {
	if (typeof value !== 'object' || value === null ||
		!('size' in value) || typeof value.size !== 'number' ||
		!('spacing' in value) || typeof value.spacing !== 'number' ||
		!Number.isInteger(value.size) || value.size < 100 || value.size > 280 ||
		!Number.isInteger(value.spacing) || value.spacing < 0 || value.spacing > 48 ||
		value.spacing % 2 !== 0) {
		throw new Error('Invalid saved book display settings');
	}
	return { size: value.size, spacing: value.spacing };
}

function syncBookDisplay(): void {
	const effective = override.value ?? coverDefaults[screenClass.value];
	bookDisplay.size = effective.size;
	bookDisplay.spacing = effective.spacing;
}

/** Auto uses the screen-class defaults; a saved override selects a preset or reports custom. */
export function currentBookDisplayChoice(): BookDisplayChoice | 'custom' {
	const current = override.value;
	if (!current) return 'auto';
	const preset = BOOK_DISPLAY_PRESETS.find(
		(candidate) => candidate.size === current.size && candidate.spacing === current.spacing
	);
	return preset?.id ?? 'custom';
}

/** Returns the next cover-size choice in the five-state cycle. */
export function nextBookDisplayChoice(current: BookDisplayChoice | number): BookDisplayChoice {
	if (current === 'auto') return 'small';
	if (typeof current === 'string') {
		const index = BOOK_DISPLAY_CYCLE.indexOf(current);
		return BOOK_DISPLAY_CYCLE[(index + 1) % BOOK_DISPLAY_CYCLE.length];
	}
	const exact = BOOK_DISPLAY_PRESETS.findIndex((preset) => preset.size === current);
	if (exact >= 0) return BOOK_DISPLAY_CYCLE[exact + 1];
	const larger = BOOK_DISPLAY_PRESETS.find((preset) => preset.size > current);
	return larger?.id ?? 'small';
}

export function applyBookDisplayChoice(choice: BookDisplayChoice): void {
	if (choice === 'auto') resetBookDisplay();
	else applyBookDisplayPreset(choice);
}

export function resetBookDisplay(): void {
	try {
		storage()?.removeItem(STORAGE_KEY);
	} catch (error) {
		console.error('Could not clear book display settings', error);
	}
	override.value = null;
	syncBookDisplay();
}

export function initializeBookDisplay(): () => void {
	if (typeof window === 'undefined') return () => {};
	try {
		const stored = storage()?.getItem(STORAGE_KEY);
		override.value = stored === null || stored === undefined
			? null
			: parsePreferences(JSON.parse(stored));
	} catch (error) {
		console.error('Could not restore book display settings', error);
		override.value = null;
	}
	screenClass.value = screenClassForWidth(window.innerWidth);
	syncBookDisplay();

	const syncResize = () => {
		screenClass.value = screenClassForWidth(window.innerWidth);
		syncBookDisplay();
	};
	const syncStorage = (event: StorageEvent) => {
		if (event.key === STORAGE_KEY) {
			try {
				override.value = event.newValue === null
					? null
					: parsePreferences(JSON.parse(event.newValue));
			} catch (error) {
				console.error('Could not restore book display settings', error);
				override.value = null;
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

export function updateBookDisplay(update: Partial<BookDisplayPreferences>): void {
	const next = parsePreferences({
		size: update.size ?? bookDisplay.size,
		spacing: update.spacing ?? bookDisplay.spacing
	});
	override.value = next;
	syncBookDisplay();
	try {
		storage()?.setItem(STORAGE_KEY, JSON.stringify(next));
	} catch (error) {
		console.error('Could not save book display settings', error);
	}
}

export function applyBookDisplayPreset(id: BookDisplayPresetId): void {
	const preset = BOOK_DISPLAY_PRESETS.find((candidate) => candidate.id === id);
	if (preset) updateBookDisplay({ size: preset.size, spacing: preset.spacing });
}

/** Inline CSS variables sizing and spacing covers inside a `book-grid` container. */
export function bookGridStyle(): string {
	return `--book-cover-size: ${bookDisplay.size}px; --book-cover-spacing: ${bookDisplay.spacing}px`;
}
