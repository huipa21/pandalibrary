import { api } from '#lib/api/client.js';

/** Viewer capabilities that are not part of the public session profile. */
export interface Capabilities {
	/** Administrators, and users who own or edit at least one live public library. */
	readonly can_upload_public: boolean;
	readonly personal_library_id: number | null;
	readonly private_shelf_unlocked: boolean;
}

/** Loads `GET /api/v1/me/capabilities` for the signed-in viewer. */
export async function getCapabilities(signal?: AbortSignal): Promise<Capabilities> {
	return api.request<Capabilities>('/me/capabilities', { signal });
}
