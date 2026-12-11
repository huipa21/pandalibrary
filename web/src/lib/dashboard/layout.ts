export const DASHBOARD_SECTIONS = [
	'continue_reading',
	'recently_added',
	'read',
	'want_to_read'
] as const;

export type DashboardSection = (typeof DASHBOARD_SECTIONS)[number];
