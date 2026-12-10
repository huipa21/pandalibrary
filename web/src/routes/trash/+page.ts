import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// Trash moved under Others; keep old links and their query filters.
export const load: PageLoad = ({ url }) => {
	redirect(307, `/others/trash${url.search}`);
};
