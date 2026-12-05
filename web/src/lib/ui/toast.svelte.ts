import { messageDuration } from './message.js';

export type ToastKind = 'success' | 'error' | 'warning' | 'info';

export interface ToastAction {
	label: string;
	onclick: () => void;
}

export interface Toast {
	id: number;
	kind: ToastKind;
	message: string;
	durationMs: number;
	action?: ToastAction;
}

/** Keeping the stack short means a repeated failure never buries the page it describes. */
const MAX_TOASTS = 3;

const state = $state<{ items: Toast[] }>({ items: [] });
const timers = new Map<number, ReturnType<typeof setTimeout>>();
/** Ids held open by pointer/focus or pushed while the tab was hidden; a paused toast never arms on its own. */
const paused = new Set<number>();
let nextId = 1;

function clearTimer(id: number): void {
	const timer = timers.get(id);
	if (timer === undefined) return;
	clearTimeout(timer);
	timers.delete(id);
}

/** Re-arms the auto-dismiss timer; persistent toasts, paused toasts and hidden tabs arm nothing. */
function armTimer(toast: Toast): void {
	clearTimer(toast.id);
	if (toast.durationMs <= 0 || typeof window === 'undefined') return;
	if (paused.has(toast.id)) return;
	if (typeof document !== 'undefined' && document.hidden) {
		paused.add(toast.id);
		return;
	}
	timers.set(
		toast.id,
		setTimeout(() => dismissToast(toast.id), toast.durationMs)
	);
}

/** Removes a toast by index and drops every trace of it: pending timer and paused flag. */
function removeAt(index: number): void {
	const [removed] = state.items.splice(index, 1);
	clearTimer(removed.id);
	paused.delete(removed.id);
}

/**
 * Development guard: a toast pushed while a native dialog is open renders under the top layer, so the reader never
 * sees it. The dialog keeps its own receipt as an inline `AppMessage`; the toast belongs after the dialog closes.
 */
function warnIfModalOpen(): void {
	if (!import.meta.env?.DEV || typeof document === 'undefined') return;
	if (!document.querySelector?.('dialog[open]')) return;
	console.warn(
		'[toast] pushed while a modal dialog is open; use AppMessage inside the dialog or push after close'
	);
}

/** Adds a toast and returns its id. A repeated kind+message reuses the live toast instead of stacking. */
export function pushToast(input: {
	kind: ToastKind;
	message: string;
	durationMs?: number;
	action?: ToastAction;
}): number {
	warnIfModalOpen();
	const existing = state.items.find(
		(item) => item.kind === input.kind && item.message === input.message
	);
	if (existing) {
		if (!existing.action && input.action) existing.action = input.action;
		armTimer(existing);
		return existing.id;
	}

	const toast: Toast = {
		id: nextId++,
		kind: input.kind,
		message: input.message,
		durationMs: input.durationMs ?? messageDuration(input.kind)
	};
	if (input.action) toast.action = input.action;

	while (state.items.length >= MAX_TOASTS) {
		// Evicting a paused toast would discard the one the reader is actively reading.
		const index = state.items.findIndex((item) => !paused.has(item.id));
		removeAt(index === -1 ? 0 : index);
	}
	state.items.push(toast);
	armTimer(toast);
	return toast.id;
}

export function dismissToast(id: number): void {
	const index = state.items.findIndex((item) => item.id === id);
	if (index === -1) return;
	removeAt(index);
}

/** Drops every failure toast, so an error from one route never floats over the next one. */
export function clearErrorToasts(): void {
	for (let index = state.items.length - 1; index >= 0; index--) {
		if (state.items[index].kind === 'error') removeAt(index);
	}
}

export function clearToasts(): void {
	for (const id of [...timers.keys()]) clearTimer(id);
	paused.clear();
	state.items = [];
}

/** Holds a toast open while the pointer or focus is on it. */
export function pauseToast(id: number): void {
	clearTimer(id);
	paused.add(id);
}

/** Restarts a paused toast from its full duration; persistent toasts stay put. */
export function resumeToast(id: number): void {
	const toast = state.items.find((item) => item.id === id);
	if (!toast) return;
	paused.delete(id);
	armTimer(toast);
}

/** Reactive read for markup; the module keeps the only mutable reference. */
export function toasts(): readonly Toast[] {
	return state.items;
}
