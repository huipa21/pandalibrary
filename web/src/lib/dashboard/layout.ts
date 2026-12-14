export const DASHBOARD_SECTIONS = [
	'continue_reading',
	'read',
	'want_to_read'
] as const;

/** The API still accepts recently_added; only the Overview row was retired. */
export type DashboardSection = (typeof DASHBOARD_SECTIONS)[number] | 'recently_added';
