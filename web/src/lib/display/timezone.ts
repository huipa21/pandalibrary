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

/** Formats the current UTC offset for an IANA time zone as `+8`, `+5:30`, or `-4`. */
export function timeZoneOffset(zone: string, at: Date = new Date()): string {
	const formatter = offsetFormatter(zone);
	if (!formatter) return '+0';
	const parts = formatter.formatToParts(at);
	const name = parts.find((part) => part.type === 'timeZoneName')?.value ?? '';
	const match = /GMT([+-])(\d{1,2})(?::(\d{2}))?/.exec(name);
	if (!match) return '+0';
	const minutes = Number(match[3] ?? '0');
	return `${match[1]}${Number(match[2])}${minutes ? `:${String(minutes).padStart(2, '0')}` : ''}`;
}

/** A time-zone option label that makes the current offset obvious. */
export function timeZoneLabel(zone: string, at: Date = new Date()): string {
	return `${zone} ${timeZoneOffset(zone, at)}`;
}

export function supportedTimeZones(): string[] {
	const intl = Intl as typeof Intl & { supportedValuesOf?: (key: 'timeZone') => string[] };
	return intl.supportedValuesOf ? intl.supportedValuesOf('timeZone') : [];
}

/** Concrete zones shown in settings, with the browser zone first. */
export function timeZoneOptions(current: string | null | undefined, browserZone: string): string[] {
	const values = new Set<string>(['UTC', ...supportedTimeZones()]);
	if (current) values.add(current);
	values.delete(browserZone);
	return [browserZone, ...values].sort((a, b) => {
		if (a === browserZone) return -1;
		if (b === browserZone) return 1;
		return a.localeCompare(b);
	});
}
