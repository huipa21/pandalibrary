export const BOOK_STATE_CHANGED_EVENT = 'pandalibrary-book-state-changed';

export interface BookStateChangedDetail {
	bookId: number;
}

export function notifyBookStateChanged(bookId: number): void {
	window.dispatchEvent(new CustomEvent<BookStateChangedDetail>(BOOK_STATE_CHANGED_EVENT, {
		detail: { bookId }
	}));
}
