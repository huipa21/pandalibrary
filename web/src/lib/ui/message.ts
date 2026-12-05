import type { ToastKind } from './toast.svelte.js';

const BOX_CLASSES: Record<ToastKind, string> = {
	success: 'rounded-md border border-emerald-300 bg-emerald-50 p-3 text-sm text-emerald-950',
	error: 'rounded-md border border-red-300 bg-red-50 p-3 text-sm text-red-950',
	warning: 'rounded-md border border-amber-300 bg-amber-50 p-3 text-sm text-amber-950',
	info: 'rounded-md border border-sky-300 bg-sky-50 p-3 text-sm text-sky-950'
};

const ICONS: Record<ToastKind, 'check' | 'circle-alert' | 'triangle-alert' | 'info'> = {
	success: 'check',
	error: 'circle-alert',
	warning: 'triangle-alert',
	info: 'info'
};

const DURATIONS: Record<ToastKind, number> = {
	success: 5000,
	error: 0,
	warning: 8000,
	info: 5000
};

/** Border, background and text classes for a message surface. */
export function messageBox(kind: ToastKind): string {
	return BOX_CLASSES[kind];
}

/** Icon that carries the severity; the colour alone is not an accessible signal. */
export function messageIcon(kind: ToastKind): 'check' | 'circle-alert' | 'triangle-alert' | 'info' {
	return ICONS[kind];
}

/** Live-region role: failures interrupt, confirmations and advisories wait for a pause in speech. */
export function messageRole(kind: ToastKind): 'alert' | 'status' {
	return kind === 'error' ? 'alert' : 'status';
}

/** Default toast lifetime in milliseconds; `0` means the toast stays until dismissed. */
export function messageDuration(kind: ToastKind): number {
	return DURATIONS[kind];
}
