import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// The date-range statistics page is retired; Dashboard/Reading cover its reports.
export const load: PageLoad = () => {
	redirect(307, '/');
};
