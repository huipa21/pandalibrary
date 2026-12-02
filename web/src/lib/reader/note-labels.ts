import * as m from '#lib/paraglide/messages.js';
import type { NoteColor } from './annotations.js';

const COLOR_NAMES: Record<NoteColor, () => string> = {
	yellow: m['rp3.yellow'],
	green: m['rp3.green'],
	blue: m['rp3.blue'],
	pink: m['rp3.pink'],
	orange: m['rp3.orange'],
	purple: m['rp3.purple'],
	red: m['rp3.red'],
	teal: m['rp3.teal'],
	lime: m['rp3.lime'],
	gray: m['rp3.gray']
};

/** Localized display name of a sticky-note tint. */
export function noteColorName(color: NoteColor): string {
	return COLOR_NAMES[color]();
}
