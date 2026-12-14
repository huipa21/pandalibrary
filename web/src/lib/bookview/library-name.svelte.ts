import { untrack } from 'svelte';
import { getLibrary } from '#lib/catalog/api.js';
import { libraryDisplayName } from '#lib/libraries/display-name.js';
import * as m from '#lib/paraglide/messages.js';

/**
 * Resolves the localized library name for a book the same way every detail
 * surface shows it: the locale-independent placeholder while loading, the
 * localized system label once loaded, and a warning when the lookup fails.
 * Offline readers keep the placeholder because the library endpoint is not
 * cached.
 */
export class BookLibraryName {
	name = $state('');
	error = $state('');
	#controller: AbortController | null = null;
	#version = 0;

	reload(libraryId: number | null, online: boolean): void {
		const request = ++this.#version;
		this.#controller?.abort();
		this.error = '';
		this.name = libraryId === null ? '' : m['bv7.library_fallback']({ id: String(libraryId) });
		if (libraryId === null || !online) return;
		const controller = new AbortController();
		this.#controller = controller;
		void getLibrary(libraryId).then(
			(library) => {
				if (request === this.#version) this.name = libraryDisplayName(library);
			},
			(cause: unknown) => {
				if (request !== this.#version) return;
				console.error('Could not load the library name', cause);
				this.error = m['bv7.library_failure']();
			}
		);
	}

	destroy(): void {
		this.#controller?.abort();
		this.#version += 1;
	}
}

export function createBookLibraryName(
	getLibraryId: () => number | null,
	getOnline: () => boolean
): BookLibraryName {
	const state = new BookLibraryName();
	$effect(() => {
		const libraryId = getLibraryId();
		const online = getOnline();
		untrack(() => state.reload(libraryId, online));
		return () => state.destroy();
	});
	return state;
}
