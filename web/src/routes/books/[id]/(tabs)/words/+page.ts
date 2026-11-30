import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// Words are annotations now; keep old links working.
export const load: PageLoad = ({ params, url }) => {
	redirect(307, `/books/${encodeURIComponent(params.id)}/highlights${url.search}`);
};
