/**
 * Undo history for the plain `<textarea>` note editor.
 *
 * The editor owns the element and the caret; this module owns the step list. It is DOM-free and
 * clock-free — callers pass the current time — so the coalescing window stays testable.
 */

/** One undo step: the field value plus the caret that belongs to it. */
export interface NoteSnapshot {
	body: string;
	start: number;
	end: number;
}

export interface NoteHistory {
	entries: NoteSnapshot[];
	index: number;
	/** Clock reading of the newest coalescable edit; 0 means the next edit opens a new step. */
	lastEditAt: number;
}

/** Oldest steps are dropped past this depth so a long session cannot grow without bound. */
export const NOTE_HISTORY_LIMIT = 100;
/** Keystrokes closer together than this collapse into a single undo step. */
export const NOTE_HISTORY_COALESCE_MS = 600;

export interface EditOptions {
	/** Merge this edit into the step on top while the typing burst continues. */
	coalesce: boolean;
	/** Clock reading used to measure the coalescing window. */
	now: number;
}

export function createHistory(initial: NoteSnapshot, now = 0): NoteHistory {
	return { entries: [initial], index: 0, lastEditAt: now };
}

function sameSnapshot(a: NoteSnapshot, b: NoteSnapshot): boolean {
	return a.body === b.body && a.start === b.start && a.end === b.end;
}

/**
 * Records the field's newest state, dropping any redo tail. `coalesce` merges a keystroke into the
 * step already on top while typing continues; a forced edit always opens a step of its own.
 */
export function recordEdit(history: NoteHistory, next: NoteSnapshot, options: EditOptions): NoteHistory {
	const { coalesce, now } = options;
	// A new edit after Undo discards the branch that is no longer reachable.
	const entries = history.entries.slice(0, history.index + 1);
	const current = entries[entries.length - 1];
	// Steps that leave the field untouched (an IME commit followed by its input event) add nothing.
	if (current && sameSnapshot(current, next)) return history;
	const merging = coalesce && history.index > 0 && now - history.lastEditAt < NOTE_HISTORY_COALESCE_MS;
	if (merging) {
		// Overwrite the step in place. A typing burst is one step, and that step has to end up holding
		// the latest text: a step that kept only its first keystroke would make Undo jump past text the
		// reader can still see, and would stop Undo→Redo from round-tripping.
		entries[entries.length - 1] = next;
		return { entries, index: history.index, lastEditAt: now };
	}
	entries.push(next);
	if (entries.length > NOTE_HISTORY_LIMIT) entries.shift();
	return {
		entries,
		index: entries.length - 1,
		// A forced step closes the window, so the next keystroke starts a step of its own.
		lastEditAt: coalesce ? now : 0
	};
}

export function canUndo(history: NoteHistory): boolean {
	return history.index > 0;
}

export function canRedo(history: NoteHistory): boolean {
	return history.index < history.entries.length - 1;
}

/** Stepping back leaves the coalescing window closed, so editing after Undo starts a fresh step. */
export function undoStep(history: NoteHistory): NoteHistory {
	if (!canUndo(history)) return history;
	return { ...history, index: history.index - 1, lastEditAt: 0 };
}

export function redoStep(history: NoteHistory): NoteHistory {
	if (!canRedo(history)) return history;
	return { ...history, index: history.index + 1, lastEditAt: 0 };
}

export function resetHistory(initial: NoteSnapshot): NoteHistory {
	return createHistory(initial);
}
