import * as m from '#lib/paraglide/messages.js';
import type { ToastKind } from './toast.svelte.js';

/**
 * One neutral card for every notification; severity is carried by a 3px rail, a tinted icon
 * badge and the icon itself. Tinting the whole body would make five kinds on screen shout at
 * once, so the surface stays neutral and the semantic colour stays a signal.
 */
const CARD = 'rounded-xl border border-slate-200 bg-white text-slate-900 shadow-[0_10px_30px_-18px_rgb(15_23_42/45%)]';

/** Left rail colour per kind. */
const RAIL: Record<ToastKind, string> = {
	primary: 'bg-slate-400',
	success: 'bg-emerald-600',
	warning: 'bg-amber-500',
	info: 'bg-sky-500',
	error: 'bg-red-600'
};

/** 28px icon badge behind the severity glyph. */
const BADGE: Record<ToastKind, string> = {
	primary: 'bg-slate-100 text-slate-600',
	success: 'bg-emerald-50 text-emerald-700',
	warning: 'bg-amber-50 text-amber-700',
	info: 'bg-sky-50 text-sky-700',
	error: 'bg-red-50 text-red-700'
};

const ICONS: Record<ToastKind, 'message' | 'check' | 'triangle-alert' | 'info' | 'circle-alert'> = {
	primary: 'message',
	success: 'check',
	warning: 'triangle-alert',
	info: 'info',
	error: 'circle-alert'
};

/** Every notification expires; a long error window leaves time to read a failure without pinning the page. */
const DURATIONS: Record<ToastKind, number> = {
	primary: 4000,
	success: 3000,
	warning: 6000,
	info: 4000,
	error: 8000
};

const TITLES: Record<ToastKind, () => string> = {
	primary: () => m['ui.toast.primary'](),
	success: () => m['ui.toast.success'](),
	warning: () => m['ui.toast.warning'](),
	info: () => m['ui.toast.info'](),
	error: () => m['ui.toast.error']()
};

/** Border, background and text classes for a message surface. */
export function messageBox(_kind: ToastKind): string {
	return CARD;
}

/** Left rail colour class; pairs with `messageBox`. */
export function messageRail(kind: ToastKind): string {
	return RAIL[kind];
}

/** Icon badge colour classes; pairs with `messageBox`. */
export function messageBadge(kind: ToastKind): string {
	return BADGE[kind];
}

/** Icon that carries the severity; the colour alone is not an accessible signal. */
export function messageIcon(kind: ToastKind): 'message' | 'check' | 'triangle-alert' | 'info' | 'circle-alert' {
	return ICONS[kind];
}

/** Live-region role: failures interrupt, confirmations and advisories wait for a pause in speech. */
export function messageRole(kind: ToastKind): 'alert' | 'status' {
	return kind === 'error' ? 'alert' : 'status';
}

/** Default notification lifetime in milliseconds; `0` means the card stays until dismissed. */
export function messageDuration(kind: ToastKind): number {
	return DURATIONS[kind];
}

/** Title Case heading shown above the message copy. */
export function messageTitle(kind: ToastKind): string {
	return TITLES[kind]();
}
