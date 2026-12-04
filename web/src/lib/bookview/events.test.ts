import { afterEach, expect, it, vi } from 'vitest';
import { BOOK_STATE_CHANGED_EVENT, notifyBookStateChanged } from './events.js';

afterEach(() => vi.unstubAllGlobals());

it('notifies other views after book state changes', () => {
	const target = new EventTarget();
	vi.stubGlobal('window', target);
	const listener = vi.fn();
	target.addEventListener(BOOK_STATE_CHANGED_EVENT, listener);
	notifyBookStateChanged(7);
	expect((listener.mock.calls[0][0] as CustomEvent).detail).toEqual({ bookId: 7 });
});
