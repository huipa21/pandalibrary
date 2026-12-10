/** One local calendar day of reading activity. */
export interface StatsDay {
	date: string;
	active_seconds: number;
	session_count: number;
}

export interface DateRange {
	from: string;
	to: string;
}

/** One chart bar; `display` is the formatted value shown in tooltips. */
export interface Bar {
	key: string;
	label: string;
	value: number;
	display: string;
}
