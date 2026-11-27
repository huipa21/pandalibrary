const offsetFormatters = new Map<string, Intl.DateTimeFormat>();

function offsetFormatter(zone: string): Intl.DateTimeFormat | null {
	const cached = offsetFormatters.get(zone);
	if (cached) return cached;
	try {
		const formatter = new Intl.DateTimeFormat('en-US', {
			timeZone: zone,
			timeZoneName: 'shortOffset'
		});
		offsetFormatters.set(zone, formatter);
		return formatter;
	} catch {
		return null;
	}
}

function offsetParts(zone: string, at: Date): { sign: string; hours: number; minutes: number } | null {
	const formatter = offsetFormatter(zone);
	if (!formatter) return null;
	const name = formatter.formatToParts(at).find((part) => part.type === 'timeZoneName')?.value ?? '';
	const match = /GMT([+-])(\d{1,2})(?::(\d{2}))?/.exec(name);
	if (!match) return null;
	return { sign: match[1], hours: Number(match[2]), minutes: Number(match[3] ?? '0') };
}

/** Formats the current UTC offset for an IANA time zone as `+8`, `+5:30`, or `-4`. */
export function timeZoneOffset(zone: string, at: Date = new Date()): string {
	const parts = offsetParts(zone, at);
	if (!parts) return '+0';
	return `${parts.sign}${parts.hours}${parts.minutes ? `:${String(parts.minutes).padStart(2, '0')}` : ''}`;
}

/** Current offset in minutes, used to order the picker from west to east. */
export function timeZoneOffsetMinutes(zone: string, at: Date = new Date()): number {
	const parts = offsetParts(zone, at);
	if (!parts) return 0;
	const minutes = parts.hours * 60 + parts.minutes;
	return parts.sign === '-' ? -minutes : minutes;
}

/** A time-zone option label that makes the current offset obvious. */
export function timeZoneLabel(zone: string, at: Date = new Date()): string {
	return `${zone} ${timeZoneOffset(zone, at)}`;
}

export function supportedTimeZones(): string[] {
	const intl = Intl as typeof Intl & { supportedValuesOf?: (key: 'timeZone') => string[] };
	return intl.supportedValuesOf ? intl.supportedValuesOf('timeZone') : [];
}

/** Concrete zones shown in settings, ordered by current UTC offset and then name. */
export function timeZoneOptions(current: string | null | undefined, browserZone?: string): string[] {
	const values = new Set<string>(['UTC', ...supportedTimeZones()]);
	if (current) values.add(current);
	if (browserZone) values.add(browserZone);
	const at = new Date();
	return [...values].sort((a, b) =>
		timeZoneOffsetMinutes(a, at) - timeZoneOffsetMinutes(b, at) || a.localeCompare(b)
	);
}
