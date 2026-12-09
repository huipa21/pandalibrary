import { api, ApiError, type JsonValue, type ProblemDetails } from '#lib/api/client.js';
import { buildPagePath, MAX_PAGE_SIZE, type PageOptions } from '#lib/catalog/api.js';
import type { UploadVisibility } from '#lib/bookheap/types.js';
import type { DictionaryStatus } from '#lib/dictionary/types.js';
import type {
	AccessEntry,
	AdminUserDetail,
	CheckReport,
	DictionaryProvider,
	DictionaryProviderCatalogEntry,
	DictionaryProviderInput,
	DictionaryProviderList,
	DictionaryProviderPatch,
	ImportJob,
	Library,
	LibraryDetail,
	LibraryPatch,
	LibraryRole,
	MaintenanceJob,
	MaintenanceRun,
	MetadataSettings,
	Page,
	ProviderCreate,
	ProviderList,
	ProviderPatch,
	ProviderSettings,
	SourceCheck,
	User,
	UserPatch
} from './types.js';
import type { StorageLimits, StorageReport } from './storage.js';

type RequestOptions = PageOptions & { signal?: AbortSignal };
export type UserSearchCategory = 'all' | 'username' | 'display_name' | 'role' | 'locale';
type UserRequestOptions = RequestOptions & { q?: string; category?: UserSearchCategory };
type ImportRequestOptions = RequestOptions & { q?: string };

export function buildAdminUsersPath(options: UserRequestOptions = {}): string {
	const path = buildPagePath('/admin/users', options);
	const params = new URLSearchParams();
	if (options.q?.trim()) params.set('q', options.q.trim());
	if (options.category && options.category !== 'all') params.set('category', options.category);
	return params.size ? `${path}&${params}` : path;
}

export function buildAdminLibrariesPath(options: PageOptions = {}): string {
	return buildPagePath('/admin/libraries', options);
}

export function buildAccessPath(libraryID: number, options: PageOptions = {}): string {
	return buildPagePath(`/admin/libraries/${libraryID}/access`, options);
}

export function buildImportsPath(options: ImportRequestOptions = {}): string {
	const path = buildPagePath('/imports', options);
	const params = new URLSearchParams();
	if (options.q?.trim()) params.set('q', options.q.trim());
	return params.size ? `${path}&${params}` : path;
}

export async function listAdminUsers(options: UserRequestOptions = {}): Promise<Page<User>> {
	return api.request(buildAdminUsersPath(options), { signal: options.signal });
}

export interface CreateUserInput {
	username: string;
	displayName: string;
	email: string;
	password: string;
	role: string;
}

export async function createUser(input: CreateUserInput): Promise<User> {
	return (
		await api.request<{ user: User }>('/admin/users', {
			method: 'POST',
			body: {
				username: input.username,
				display_name: input.displayName,
				email: input.email,
				password: input.password,
				role: input.role
			}
		})
	).user;
}

export async function updateUser(id: number, patch: UserPatch): Promise<User> {
	const body: { [key: string]: JsonValue } = {};
	if (patch.display_name !== undefined) body.display_name = patch.display_name;
	if (patch.email !== undefined) body.email = patch.email;
	if (patch.role !== undefined) body.role = patch.role;
	if (patch.locale !== undefined) body.locale = patch.locale;
	if (patch.disabled !== undefined) body.disabled = patch.disabled;
	return (await api.request<{ user: User }>(`/admin/users/${id}`, { method: 'PATCH', body })).user;
}

/** Reads one account with its owned public libraries and private-book warning flag. */
export async function getAdminUser(id: number): Promise<AdminUserDetail> {
	return (await api.request<{ user: AdminUserDetail }>(`/admin/users/${id}`)).user;
}

/**
 * Deletes an account. `confirm` opts in to deleting one that still owns public
 * libraries or private books; without it the server answers 409 with the warning.
 */
export async function deleteUser(id: number, confirm = false): Promise<void> {
	const query = confirm ? '?confirm=1' : '';
	await api.request<{ deleted: boolean }>(`/admin/users/${id}${query}`, { method: 'DELETE' });
}

export async function resetUserPassword(id: number, password: string): Promise<void> {
	await api.request<{ reset: boolean }>(`/admin/users/${id}/reset-password`, { method: 'POST', body: { password } });
}

export async function revokeUserCredentials(id: number): Promise<void> {
	await api.request<{ revoked: boolean }>(`/admin/users/${id}/revoke-credentials`, { method: 'POST', body: {} });
}

export async function listAdminLibraries(options: RequestOptions = {}): Promise<Page<LibraryDetail>> {
	return api.request(buildAdminLibrariesPath(options), { signal: options.signal });
}

/** Collects every library for selectors, guarding against a repeated cursor. */
export async function listAllAdminLibraries(signal?: AbortSignal): Promise<LibraryDetail[]> {
	const libraries: LibraryDetail[] = [];
	const seen = new Set<string>();
	let cursor: string | null = null;
	do {
		const page: Page<LibraryDetail> = await listAdminLibraries({ cursor, limit: MAX_PAGE_SIZE, signal });
		libraries.push(...page.items);
		cursor = page.next_cursor;
		if (cursor !== null) {
			if (seen.has(cursor)) throw new Error('The libraries API returned a repeated pagination cursor.');
			seen.add(cursor);
		}
	} while (cursor !== null);
	return libraries;
}

export async function createLibrary(name: string, slug: string, icon?: string): Promise<Library> {
	return (await api.request<{ library: Library }>('/admin/libraries', {
		method: 'POST', body: { name, slug, ...(icon !== undefined ? { icon } : {}) }
	})).library;
}

export async function updateLibrary(id: number, patch: LibraryPatch): Promise<Library> {
	const body: { [key: string]: JsonValue } = {};
	if (patch.name !== undefined) body.name = patch.name;
	if (patch.slug !== undefined) body.slug = patch.slug;
	if (patch.icon !== undefined) body.icon = patch.icon;
	return (await api.request<{ library: Library }>(`/admin/libraries/${id}`, { method: 'PATCH', body })).library;
}

/** Soft delete: the library moves to Trash and stays restorable, while its books move to `destinationLibraryID`. */
export async function deleteLibrary(id: number, destinationLibraryID?: number): Promise<void> {
	const query = destinationLibraryID === undefined ? '' : `?destination_library_id=${destinationLibraryID}`;
	await api.request<{ deleted: boolean }>(`/admin/libraries/${id}${query}`, { method: 'DELETE' });
}

export async function listLibraryAccess(libraryID: number, options: RequestOptions = {}): Promise<Page<AccessEntry>> {
	return api.request(buildAccessPath(libraryID, options), { signal: options.signal });
}

/** Assigns owner, editor, or reader to a regular account (administrator only). */
export async function setLibraryAccessRole(libraryID: number, userID: number, role: LibraryRole): Promise<void> {
	await api.request<{ role: string }>(`/admin/libraries/${libraryID}/access/${userID}`, {
		method: 'PUT',
		body: { role }
	});
}

export async function revokeLibraryAccess(libraryID: number, userID: number): Promise<void> {
	await api.request<{ removed: boolean }>(`/admin/libraries/${libraryID}/access/${userID}`, { method: 'DELETE' });
}

export async function listImports(options: ImportRequestOptions = {}): Promise<Page<ImportJob>> {
	return api.request(buildImportsPath(options), { signal: options.signal });
}

export async function problemFromResponse(response: Response): Promise<ApiError> {
	const body = await response.text();
	const mediaType = response.headers.get('content-type')?.split(';', 1)[0].trim().toLowerCase();
	let problem: ProblemDetails | undefined;
	if (mediaType === 'application/problem+json') {
		try {
			const parsed: unknown = JSON.parse(body);
			if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) problem = parsed as ProblemDetails;
		} catch {
			problem = undefined;
		}
	}
	return new ApiError(response.status, response.statusText, body, problem);
}

export interface UploadOptions {
	readonly visibility?: UploadVisibility;
	readonly fetcher?: typeof fetch;
	readonly signal?: AbortSignal;
}

/**
 * Uploads one file with its visibility (public by default). The body is a FormData so
 * the browser generates the multipart boundary; the JSON client is not used.
 */
export async function uploadBook(libraryID: number, file: File, { fetcher = fetch, signal, visibility = 'public' }: UploadOptions = {}): Promise<ImportJob> {
	const form = new FormData();
	form.append('library_id', String(libraryID));
	form.append('file', file, file.name);
	form.append('visibility', visibility);
	const response = await fetcher('/api/v1/uploads', { method: 'POST', body: form, signal });
	if (!response.ok) throw await problemFromResponse(response);
	return ((await response.json()) as { job: ImportJob }).job;
}

export async function listProviders(signal?: AbortSignal): Promise<ProviderList> {
	const list = await api.request<Partial<ProviderList>>('/admin/metadata/providers', { signal });
	return { providers: list?.providers ?? [], catalog: list?.catalog ?? [] };
}

export async function createProvider(input: ProviderCreate): Promise<ProviderSettings> {
	const body: { [key: string]: JsonValue } = { provider: input.provider, enabled: input.enabled };
	if (input.priority !== undefined) body.priority = input.priority;
	if (input.base_url !== undefined) body.base_url = input.base_url;
	if (input.api_token !== undefined) body.api_token = input.api_token;
	return (
		await api.request<{ provider: ProviderSettings }>('/admin/metadata/providers', { method: 'POST', body })
	).provider;
}

export async function deleteProvider(provider: string): Promise<void> {
	await api.request(`/admin/metadata/providers/${encodeURIComponent(provider)}`, { method: 'DELETE' });
}

export async function updateProvider(provider: string, patch: ProviderPatch): Promise<ProviderSettings> {
	const body: { [key: string]: JsonValue } = {};
	if (patch.enabled !== undefined) body.enabled = patch.enabled;
	if (patch.priority !== undefined) body.priority = patch.priority;
	if (patch.base_url !== undefined) body.base_url = patch.base_url;
	if (patch.api_token !== undefined) body.api_token = patch.api_token;
	return (
		await api.request<{ provider: ProviderSettings }>(`/admin/metadata/providers/${encodeURIComponent(provider)}`, {
			method: 'PATCH',
			body
		})
	).provider;
}

/** Reads the effective administrator-tunable metadata settings. */
export async function fetchMetadataSettings(signal?: AbortSignal): Promise<MetadataSettings> {
	return (await api.request<{ settings: MetadataSettings }>('/admin/metadata/settings', { signal })).settings;
}

/** Replaces metadata settings; the PUT body is the settings object itself, not an envelope. */
export async function saveMetadataSettings(settings: MetadataSettings): Promise<MetadataSettings> {
	const body: { [key: string]: JsonValue } = {
		version: settings.version,
		auto_complete: settings.auto_complete,
		prefetch_cover: settings.prefetch_cover,
		proxy: settings.proxy,
		cover_user_agent: settings.cover_user_agent,
		cover_referer: settings.cover_referer,
		cover_hosts: settings.cover_hosts
	};
	return (await api.request<{ settings: MetadataSettings }>('/admin/metadata/settings', { method: 'PUT', body })).settings;
}

/** Probes the requested sources; an empty `providers` array selects every builtin provider. */
export async function checkAllSources(providers: string[] = [], signal?: AbortSignal): Promise<CheckReport> {
	const response = await api.request<{ report?: Partial<CheckReport> }>('/admin/metadata/providers/check', {
		method: 'POST',
		body: { providers },
		signal
	});
	return {
		providers: response?.report?.providers ?? [],
		generated_at: response?.report?.generated_at ?? 0,
		settings_hash: response?.report?.settings_hash ?? ''
	};
}

/** Probes a single named provider and returns its three-stage result. */
export async function checkSource(provider: string): Promise<SourceCheck> {
	return (
		await api.request<{ check: SourceCheck }>(`/admin/metadata/providers/${encodeURIComponent(provider)}/check`, {
			method: 'POST'
		})
	).check;
}

/** Reads the RFC 9457 `code` extension so a failed request can name its precise cause. */
export function problemCode(cause: unknown): string {
	if (!(cause instanceof ApiError)) return 'unknown';
	const code = cause.problem?.code;
	return typeof code === 'string' && code !== '' ? code : 'unknown';
}

function normalizeDictionaryProvider(provider: DictionaryProvider): DictionaryProvider {
	return {
		...provider,
		verified: provider.verified ?? false,
		directions: provider.directions ?? [],
		cached_words: provider.cached_words ?? 0
	};
}

function normalizeDictionaryCatalogEntry(entry: DictionaryProviderCatalogEntry): DictionaryProviderCatalogEntry {
	return { ...entry, directions: entry.directions ?? [] };
}

export async function listDictionaryProviders(signal?: AbortSignal): Promise<DictionaryProviderList> {
	const list = await api.request<Partial<DictionaryProviderList>>('/admin/dictionary/providers', { signal });
	return {
		providers: (list?.providers ?? []).map(normalizeDictionaryProvider),
		catalog: (list?.catalog ?? []).map(normalizeDictionaryCatalogEntry),
		cache_entries: list?.cache_entries ?? 0
	};
}

/** Adds a code-supported dictionary adapter. Custom adapters are not accepted. */
export async function createDictionaryProvider(input: DictionaryProviderInput): Promise<DictionaryProvider> {
	const body: { [key: string]: JsonValue } = { kind: input.kind };
	if (input.api_key !== undefined) body.api_key = input.api_key;
	if (input.priority !== undefined) body.priority = input.priority;
	const created = await api.request<{ provider: DictionaryProvider }>('/admin/dictionary/providers', { method: 'POST', body });
	return normalizeDictionaryProvider(created.provider);
}

export async function updateDictionaryProvider(id: number, patch: DictionaryProviderPatch): Promise<DictionaryProvider> {
	const body: { [key: string]: JsonValue } = {};
	for (const key of ['name', 'base_url', 'api_key', 'enabled', 'priority'] as const) {
		if (patch[key] !== undefined) body[key] = patch[key];
	}
	const updated = await api.request<{ provider: DictionaryProvider }>(`/admin/dictionary/providers/${id}`, { method: 'PATCH', body });
	return normalizeDictionaryProvider(updated.provider);
}

export async function deleteDictionaryProvider(id: number): Promise<void> {
	await api.request(`/admin/dictionary/providers/${id}`, { method: 'DELETE' });
}

/** Asks the server to reach the provider with its saved settings and returns the reported status. */
export async function testDictionaryProvider(id: number): Promise<DictionaryStatus> {
	const status = (await api.request<{ status: DictionaryStatus }>(`/admin/dictionary/providers/${id}/test`, { method: 'POST' })).status;
	return { directions: status?.directions ?? [], sources: status?.sources ?? [] };
}

/** Clears the server-side lookup cache and returns the number of deleted entries. */
export async function clearDictionaryCache(): Promise<number> {
	return (await api.request<{ deleted: number }>('/admin/dictionary/cache', { method: 'DELETE' }))?.deleted ?? 0;
}

export async function listMaintenanceJobs(signal?: AbortSignal): Promise<MaintenanceJob[]> {
	return (await api.request<{ jobs: MaintenanceJob[] }>('/admin/maintenance', { signal })).jobs;
}

export async function runMaintenanceJob(name: string): Promise<MaintenanceRun> {
	return (await api.request<{ run: MaintenanceRun }>(`/admin/maintenance/${encodeURIComponent(name)}`, { method: 'POST' })).run;
}

/** Reads the site-wide storage report together with the current private shelf limits. */
export async function fetchStorageReport(signal?: AbortSignal): Promise<{ report: StorageReport; settings: StorageLimits }> {
	return api.request<{ report: StorageReport; settings: StorageLimits }>('/admin/storage', { signal });
}

/** Replaces the private shelf limits; the PUT body is the limits object itself, not an envelope. */
export async function saveStorageSettings(limits: StorageLimits): Promise<StorageLimits> {
	const body: { [key: string]: JsonValue } = {
		version: limits.version,
		max_books: limits.max_books,
		max_files: limits.max_files,
		max_bytes: limits.max_bytes
	};
	return (await api.request<{ settings: StorageLimits }>('/admin/storage/settings', { method: 'PUT', body })).settings;
}
