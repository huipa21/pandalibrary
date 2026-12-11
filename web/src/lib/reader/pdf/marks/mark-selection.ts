import { isPdfLocator, type Highlight, type ReaderSelection } from '../../types.js';
import { captureWordbookSelection } from '../../wordbook-selection.js';

/**
 * Rebuilds the selection an existing PDF mark stands for, so the mark toolbar can offer the
 * actions that normally need live text (lookup, wordbook, bookmark) without a native range.
 * Returns null for page-only and legacy rows, which carry no text to act on.
 */
export function markSelection(row: Highlight | null | undefined): ReaderSelection | null {
	if (!row || !isPdfLocator(row.locator) || !row.text.trim()) return null;
	return captureWordbookSelection({
		text: row.text,
		fraction: row.position,
		locator: row.locator,
		...(row.chapter ? { chapter: row.chapter } : {})
	});
}
