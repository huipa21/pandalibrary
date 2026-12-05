import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
	clearErrorToasts,
	clearToasts,
	dismissToast,
	pauseToast,
	pushToast,
	resumeToast,
	toasts
} from './toast.svelte.js';

beforeEach(() => {
	vi.useFakeTimers();
	// The store only arms timers in a browser; the node test env needs a `window` to exercise expiry.
	vi.stubGlobal('window', globalThis);
	clearToasts();
});

afterEach(() => {
	clearToasts();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('toast store', () => {
	it('adds a toast with the default duration for its kind', () => {
		const id = pushToast({ kind: 'success', message: 'Shelf saved' });
		const [toast] = toasts();

		expect(toast.id).toBe(id);
		expect(toast.kind).toBe('success');
		expect(toast.durationMs).toBe(5000);
	});

	it('keeps one toast per kind and message and returns the existing id', () => {
		const first = pushToast({ kind: 'error', message: 'Could not save' });
		const second = pushToast({ kind: 'error', message: 'Could not save' });

		expect(toasts()).toHaveLength(1);
		expect(second).toBe(first);
	});

	it('refreshes the pending timer when the same toast is pushed again', () => {
		pushToast({ kind: 'success', message: 'Shelf saved' });
		vi.advanceTimersByTime(4000);
		pushToast({ kind: 'success', message: 'Shelf saved' });

		expect(toasts()).toHaveLength(1);
		vi.advanceTimersByTime(4999);
		expect(toasts()).toHaveLength(1);
		vi.advanceTimersByTime(1);
		expect(toasts()).toHaveLength(0);
	});

	it('attaches an action that a repeated push supplies', () => {
		const onclick = vi.fn();
		const id = pushToast({ kind: 'success', message: 'Book deleted' });

		pushToast({ kind: 'success', message: 'Book deleted', action: { label: 'Undo', onclick } });

		expect(toasts()).toHaveLength(1);
		expect(toasts()[0].id).toBe(id);
		expect(toasts()[0].action?.label).toBe('Undo');
	});

	it('caps the stack at three toasts and drops the oldest', () => {
		pushToast({ kind: 'info', message: 'One' });
		pushToast({ kind: 'info', message: 'Two' });
		pushToast({ kind: 'info', message: 'Three' });
		pushToast({ kind: 'info', message: 'Four' });

		expect(toasts().map((toast) => toast.message)).toEqual(['Two', 'Three', 'Four']);
	});

	it('evicts the oldest unpaused toast before a paused one', () => {
		const pausedID = pushToast({ kind: 'info', message: 'One' });
		pauseToast(pausedID);
		pushToast({ kind: 'info', message: 'Two' });
		pushToast({ kind: 'info', message: 'Three' });
		pushToast({ kind: 'info', message: 'Four' });

		expect(toasts().map((toast) => toast.message)).toEqual(['One', 'Three', 'Four']);
	});

	it('falls back to the oldest toast when every toast is paused', () => {
		const ids = ['One', 'Two', 'Three'].map((message) => pushToast({ kind: 'success', message }));
		for (const id of ids) pauseToast(id);

		pushToast({ kind: 'success', message: 'Four' });

		expect(toasts().map((toast) => toast.message)).toEqual(['Two', 'Three', 'Four']);
	});

	it('auto-dismisses a success toast after 5000ms', () => {
		pushToast({ kind: 'success', message: 'Shelf saved' });

		vi.advanceTimersByTime(4999);
		expect(toasts()).toHaveLength(1);
		vi.advanceTimersByTime(1);
		expect(toasts()).toHaveLength(0);
	});

	it('never auto-dismisses an error toast', () => {
		pushToast({ kind: 'error', message: 'Could not save' });

		vi.advanceTimersByTime(60_000);
		expect(toasts()).toHaveLength(1);
	});

	it('never arms a timer for an explicit zero duration', () => {
		pushToast({ kind: 'info', message: 'Sync complete', durationMs: 0 });

		vi.advanceTimersByTime(60_000);
		expect(toasts()).toHaveLength(1);
	});

	it('honours an explicit duration over the kind default', () => {
		pushToast({ kind: 'warning', message: 'Sync paused', durationMs: 1000 });

		expect(toasts()[0].durationMs).toBe(1000);
		vi.advanceTimersByTime(1000);
		expect(toasts()).toHaveLength(0);
	});

	it('stores the action without invoking it', () => {
		const onclick = vi.fn();
		pushToast({ kind: 'success', message: 'Book deleted', action: { label: 'Undo', onclick } });

		expect(toasts()[0].action?.label).toBe('Undo');
		expect(onclick).not.toHaveBeenCalled();
	});

	it('removes a dismissed toast and clears its pending timer', () => {
		const id = pushToast({ kind: 'success', message: 'Shelf saved' });

		dismissToast(id);
		expect(toasts()).toHaveLength(0);
		vi.advanceTimersByTime(10_000);
		expect(toasts()).toHaveLength(0);
	});

	it('empties the queue on clear', () => {
		pushToast({ kind: 'success', message: 'Shelf saved' });
		pushToast({ kind: 'info', message: 'Sync complete' });

		clearToasts();
		expect(toasts()).toHaveLength(0);
	});

	it('holds a paused toast open and lets it expire after resuming', () => {
		const id = pushToast({ kind: 'success', message: 'Shelf saved' });

		pauseToast(id);
		vi.advanceTimersByTime(10_000);
		expect(toasts()).toHaveLength(1);

		resumeToast(id);
		vi.advanceTimersByTime(5000);
		expect(toasts()).toHaveLength(0);
	});

	it('keeps a paused toast open when the same message is pushed again', () => {
		const id = pushToast({ kind: 'success', message: 'Shelf saved' });
		pauseToast(id);
		pushToast({ kind: 'success', message: 'Shelf saved' });

		vi.advanceTimersByTime(10_000);
		expect(toasts()).toHaveLength(1);

		resumeToast(id);
		vi.advanceTimersByTime(5000);
		expect(toasts()).toHaveLength(0);
	});

	it('starts a toast pushed while the tab is hidden paused', () => {
		vi.stubGlobal('document', { hidden: true });
		const id = pushToast({ kind: 'success', message: 'Shelf saved' });

		vi.advanceTimersByTime(10_000);
		expect(toasts()).toHaveLength(1);

		vi.stubGlobal('document', { hidden: false });
		resumeToast(id);
		vi.advanceTimersByTime(5000);
		expect(toasts()).toHaveLength(0);
	});

	it('clears every error toast and keeps the other kinds', () => {
		pushToast({ kind: 'error', message: 'Could not save' });
		pushToast({ kind: 'success', message: 'Shelf saved' });
		pushToast({ kind: 'info', message: 'Sync queued' });

		clearErrorToasts();
		expect(toasts().map((toast) => toast.kind)).toEqual(['success', 'info']);

		clearToasts();
		pushToast({ kind: 'error', message: 'Could not delete' });
		pushToast({ kind: 'warning', message: 'Sync paused' });

		clearErrorToasts();
		expect(toasts().map((toast) => toast.kind)).toEqual(['warning']);
	});

	it('clears the pending timer of a cleared error toast', () => {
		pushToast({ kind: 'error', message: 'Could not save', durationMs: 1000 });
		pushToast({ kind: 'success', message: 'Shelf saved' });

		clearErrorToasts();
		expect(toasts().map((toast) => toast.kind)).toEqual(['success']);
		// Only the success timer survives; the cleared error one can no longer fire.
		expect(vi.getTimerCount()).toBe(1);

		vi.advanceTimersByTime(5000);
		expect(toasts()).toHaveLength(0);
	});

	it('drops the paused entry of a cleared error toast', () => {
		const id = pushToast({ kind: 'error', message: 'Could not save' });
		pauseToast(id);

		clearErrorToasts();
		expect(toasts()).toHaveLength(0);
		expect(() => resumeToast(id)).not.toThrow();
		expect(toasts()).toHaveLength(0);
	});

	it('pushes without a DOM and stays inert', () => {
		vi.stubGlobal('document', undefined);

		expect(() => pushToast({ kind: 'error', message: 'Could not save' })).not.toThrow();
		expect(toasts().map((toast) => toast.message)).toEqual(['Could not save']);
	});

	it('warns only when a modal dialog is open', () => {
		const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});

		vi.stubGlobal('document', { hidden: false, querySelector: () => null });
		pushToast({ kind: 'success', message: 'Shelf saved' });
		expect(warn).not.toHaveBeenCalled();

		vi.stubGlobal('document', { hidden: false, querySelector: () => ({ tagName: 'DIALOG' }) });
		pushToast({ kind: 'success', message: 'Shelf renamed' });
		expect(warn).toHaveBeenCalledWith(expect.stringContaining('modal dialog'));

		warn.mockRestore();
	});
});
