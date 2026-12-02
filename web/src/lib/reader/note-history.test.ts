import { describe, expect, it } from 'vitest';
import {
	canRedo,
	canUndo,
	createHistory,
	NOTE_HISTORY_COALESCE_MS,
	NOTE_HISTORY_LIMIT,
	recordEdit,
	redoStep,
	resetHistory,
	undoStep,
	type NoteHistory,
	type NoteSnapshot
} from './note-history.js';

const START: NoteSnapshot = { body: '', start: 0, end: 0 };

/** One keystroke: appended text with the caret after it. */
function typed(body: string): NoteSnapshot {
	return { body, start: body.length, end: body.length };
}

describe('createHistory', () => {
	it('starts on a single step with nothing to undo or redo', () => {
		const history = createHistory(START);
		expect(history.entries).toEqual([START]);
		expect(history.index).toBe(0);
		expect(history.lastEditAt).toBe(0);
		expect(canUndo(history)).toBe(false);
		expect(canRedo(history)).toBe(false);
	});
});

describe('recordEdit coalescing', () => {
	it('keeps one step holding the latest body of a typing burst', () => {
		let history = createHistory(START);
		history = recordEdit(history, typed('h'), { coalesce: true, now: 1000 });
		history = recordEdit(history, typed('he'), { coalesce: true, now: 1100 });
		history = recordEdit(history, typed('hel'), { coalesce: true, now: 1200 });
		expect(history.entries).toEqual([START, typed('hel')]);
		expect(history.index).toBe(1);
	});

	it('undoes a coalesced burst to the boundary and redoes the exact prior text', () => {
		let history = createHistory(START);
		history = recordEdit(history, typed('a'), { coalesce: true, now: 1000 });
		history = recordEdit(history, typed('ab'), { coalesce: true, now: 1100 });

		const undone = undoStep(history);
		expect(undone.entries[undone.index]).toEqual(START);

		const redone = redoStep(undone);
		expect(redone.entries[redone.index]).toEqual(typed('ab'));
	});

	it('splits steps once the pause passes the coalescing window', () => {
		let history = createHistory(START);
		history = recordEdit(history, typed('a'), { coalesce: true, now: 1000 });
		history = recordEdit(history, typed('ab'), { coalesce: true, now: 1000 + NOTE_HISTORY_COALESCE_MS + 1 });
		expect(history.entries).toEqual([START, typed('a'), typed('ab')]);
		expect(history.index).toBe(2);
	});

	it('always pushes for a forced edit, so a following keystroke starts a new step', () => {
		let history = createHistory(START);
		history = recordEdit(history, typed('**a**'), { coalesce: false, now: 1000 });
		expect(history.entries).toHaveLength(2);
		expect(history.lastEditAt).toBe(0);
		history = recordEdit(history, typed('**a**b'), { coalesce: true, now: 1001 });
		// The forced step closed the window, so even a keystroke one millisecond later is its own step.
		expect(history.entries).toEqual([START, typed('**a**'), typed('**a**b')]);
	});

	it('ignores a step that repeats the current snapshot', () => {
		let history = createHistory(START);
		history = recordEdit(history, typed('a'), { coalesce: false, now: 1000 });
		const before = history;
		history = recordEdit(history, typed('a'), { coalesce: false, now: 2000 });
		expect(history).toBe(before);
		expect(history.entries).toHaveLength(2);
	});
});

describe('recordEdit after undo', () => {
	it('truncates the redo tail', () => {
		let history = createHistory(START);
		history = recordEdit(history, typed('a'), { coalesce: false, now: 1000 });
		history = recordEdit(history, typed('ab'), { coalesce: false, now: 2000 });
		history = undoStep(history);
		expect(canRedo(history)).toBe(true);

		history = recordEdit(history, typed('az'), { coalesce: true, now: 3000 });
		expect(history.entries).toEqual([START, typed('a'), typed('az')]);
		expect(history.index).toBe(2);
		expect(canRedo(history)).toBe(false);
	});

	it('starts a new step instead of merging into the step Undo landed on', () => {
		let history = createHistory(START);
		history = recordEdit(history, typed('a'), { coalesce: false, now: 1000 });
		history = undoStep(history);
		history = recordEdit(history, typed('b'), { coalesce: true, now: 1001 });
		expect(history.entries).toEqual([START, typed('b')]);
	});
});

describe('history limits', () => {
	it('drops the oldest step past the limit and keeps the index on the newest', () => {
		let history = createHistory(START);
		for (let step = 1; step <= NOTE_HISTORY_LIMIT + 5; step += 1) {
			history = recordEdit(history, typed('x'.repeat(step)), { coalesce: false, now: step * 1000 });
		}
		expect(history.entries).toHaveLength(NOTE_HISTORY_LIMIT);
		expect(history.index).toBe(NOTE_HISTORY_LIMIT - 1);
		// The oldest surviving step is no longer the initial one.
		expect(history.entries[0]).toEqual(typed('x'.repeat(6)));
		expect(canRedo(history)).toBe(false);
	});

	it('clamps undo at the first step and redo at the last', () => {
		const history = createHistory(START);
		expect(undoStep(history)).toBe(history);
		expect(redoStep(history)).toBe(history);
	});
});

describe('resetHistory', () => {
	it('clears every step back to the given snapshot', () => {
		let history: NoteHistory = createHistory(START);
		history = recordEdit(history, typed('a'), { coalesce: false, now: 1000 });
		history = recordEdit(history, typed('ab'), { coalesce: false, now: 2000 });

		const reset = resetHistory({ body: 'ab', start: 2, end: 2 });
		expect(reset).toEqual({ entries: [{ body: 'ab', start: 2, end: 2 }], index: 0, lastEditAt: 0 });
		expect(canUndo(reset)).toBe(false);
		expect(canRedo(reset)).toBe(false);
	});
});
