import * as m from '#lib/paraglide/messages.js';
import { isMarkColor, MARK_PRESETS, resolveMarkColor } from '#lib/reader/annotations.js';
import { UNKNOWN_FORMAT, type AnnotationType } from './highlights-model.js';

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

/** Filter-option label per annotation type; `inserts` covers text, ink and image page annotations. */
export function typeOptionLabel(type: AnnotationType): string {
	switch (type) {
		case 'comment':
			return m['notes.kind.note']();
		case 'highlight':
			return m['pv10.highlight']();
		case 'underline':
			return m['pv10.underline']();
		case 'strikeout':
			return m['pv10.strikeout']();
		case 'inserts':
			return m['bv9.type_inserts']();
	}
}

/** One type label per mark: a mark carrying a comment body reads as a comment, otherwise its style. */
export function typeLabel(style: string | undefined, body: string): string {
	if (body.trim()) return m['notes.kind.note']();
	return style !== undefined && Object.hasOwn(STYLE_NAMES, style) ? STYLE_NAMES[style]() : m['pv10.highlight']();
}

export function formatLabel(format: string): string {
	return format === UNKNOWN_FORMAT ? m['bv9.format_unknown']() : format.toUpperCase();
}
