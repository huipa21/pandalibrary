import * as m from '#lib/paraglide/messages.js';
import { isMarkColor, MARK_PRESETS, resolveMarkColor } from '#lib/reader/annotations.js';
import { UNKNOWN_FORMAT } from './highlights-model.js';

const COLOR_NAMES: Record<string, () => string> = {
	yellow: m['bv9.color_yellow'],
	blue: m['bv9.color_blue'],
	red: m['bv9.color_red'],
	orange: m['bv9.color_orange'],
	green: m['bv9.color_green'],
	purple: m['bv9.color_purple'],
	pink: m['bv9.color_pink']
};

export function colorName(color: string): string {
	const key = color.toLowerCase();
	if (isMarkColor(key)) {
		const hex = resolveMarkColor(key);
		const preset = MARK_PRESETS.find((entry) => resolveMarkColor(entry.value) === hex);
		return preset ? m[preset.name]() : hex;
	}
	return Object.hasOwn(COLOR_NAMES, key) ? COLOR_NAMES[key]() : color;
}

const STYLE_NAMES: Record<string, () => string> = {
	highlight: m['pv10.highlight'],
	underline: m['pv10.underline'],
	strikeout: m['pv10.strikeout']
};

/** One type label per mark: a mark carrying notes reads as a comment, otherwise its style. */
export function typeLabel(style: string | undefined, noteCount: number): string {
	if (noteCount > 0) return m['notes.kind.note']();
	return style !== undefined && Object.hasOwn(STYLE_NAMES, style) ? STYLE_NAMES[style]() : m['pv10.highlight']();
}

export function formatLabel(format: string): string {
	return format === UNKNOWN_FORMAT ? m['bv9.format_unknown']() : format.toUpperCase();
}
