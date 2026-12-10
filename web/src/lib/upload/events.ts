import { notifyBooksChanged } from '#lib/catalog/events.js';

/** Window event (no payload) dispatched after a library's book set or shelf counts change. */
export const SHELVES_CHANGED_EVENT = 'pandalibrary-shelves-changed';

/** Refreshes every book list, shelf count and sidebar entry after an accepted upload. */
export function notifyUploadChanged(target: EventTarget | undefined = globalThis.window): void {
	notifyBooksChanged(target);
	target?.dispatchEvent(new Event(SHELVES_CHANGED_EVENT));
}
