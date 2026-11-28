import { ApiError } from '#lib/api/client.js';
import type {
	DictionaryProvider,
	DictionaryProviderInput,
	DictionaryProviderKind,
	DictionaryProviderPatch,
	Library,
	LibraryPatch,
	ProviderCreate,
	ProviderPatch,
	ProviderSettings,
	User,
	UserPatch
} from './types.js';

const encoder = new TextEncoder();
const CONTROL_CHARACTERS = /[\u0000-\u001f\u007f-\u009f]/;
const SLUG = /^[a-z0-9][a-z0-9-]*$/;
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

export const MAX_LIBRARY_NAME_BYTES = 1024;
export const MAX_LIBRARY_SLUG_LENGTH = 128;
export const MAX_PROVIDER_PRIORITY = 10000;
export const MAX_PROVIDER_TOKEN_BYTES = 8192;
export const MAX_USERNAME_BYTES = 64;
export const MAX_DISPLAY_NAME_BYTES = 128;
export const MAX_EMAIL_LENGTH = 254;
export const MIN_PASSWORD_LENGTH = 8;
export const MAX_PASSWORD_LENGTH = 32;

/** Returns a positive safe integer ID, or null for anything else. */
export function parsePositiveID(value: string): number | null {
	const text = value.trim();
	if (!/^\d{1,16}$/.test(text)) return null;
	const id = Number(text);
	return Number.isSafeInteger(id) && id > 0 ? id : null;
}

export type UserFieldError =
	| 'username_required'
	| 'username_too_long'
	| 'username_invalid'
	| 'display_name_too_long'
	| 'email_invalid'
	| 'password_required'
	| 'password_too_short'
	| 'password_too_long'
	| 'role_invalid'
	| 'locale_invalid'
	| 'no_changes';

export interface UserFormDraft {
	username: string;
	displayName: string;
	email?: string;
	password: string;
	role: string;
	locale: string;
}

export type UserFormResult =
	| { readonly ok: true; readonly draft: UserFormDraft }
	| { readonly ok: false; readonly field: 'username' | 'display_name' | 'email' | 'password' | 'role' | 'locale' | 'form'; readonly error: UserFieldError };


/** Generates a temporary password using the platform CSPRNG when available. */
export function generatePassword(length: number = 16): string {
	const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
	const limit = 256 - (256 % alphabet.length);
	const result: string[] = [];
	const cryptoAPI = globalThis.crypto;
	if (cryptoAPI?.getRandomValues) {
		while (result.length < length) {
			const bytes = new Uint8Array(Math.max(length * 2, 16));
			cryptoAPI.getRandomValues(bytes);
			for (const byte of bytes) {
				if (byte < limit) result.push(alphabet[byte % alphabet.length]);
				if (result.length === length) break;
			}
		}
		return result.join('');
	}
	for (let index = 0; index < length; index += 1) {
		result.push(alphabet[Math.floor(Math.random() * alphabet.length)]);
	}
	return result.join('');
}

/** Mirrors UX7's user field rules so obvious mistakes are reported before submitting. */
export function validateUserDraft(draft: Partial<UserFormDraft>, requirePassword: boolean = false): UserFormResult {
	const username = (draft.username ?? '').trim();
	if (!username) return { ok: false, field: 'username', error: 'username_required' };
	if (encoder.encode(username).length > MAX_USERNAME_BYTES) return { ok: false, field: 'username', error: 'username_too_long' };
	if (CONTROL_CHARACTERS.test(username)) return { ok: false, field: 'username', error: 'username_invalid' };

	const displayName = (draft.displayName ?? '').trim();
	if (encoder.encode(displayName).length > MAX_DISPLAY_NAME_BYTES) {
		return { ok: false, field: 'display_name', error: 'display_name_too_long' };
	}

	const email = (draft.email ?? '').trim();
	if (email.length > MAX_EMAIL_LENGTH || CONTROL_CHARACTERS.test(email) || (email !== '' && !EMAIL.test(email))) {
		return { ok: false, field: 'email', error: 'email_invalid' };
	}

	const password = draft.password ?? '';
	const passwordLength = Array.from(password).length;
	if (requirePassword) {
		if (!password) return { ok: false, field: 'password', error: 'password_required' };
	}
	if (password) {
		if (passwordLength < MIN_PASSWORD_LENGTH) return { ok: false, field: 'password', error: 'password_too_short' };
		if (passwordLength > MAX_PASSWORD_LENGTH) return { ok: false, field: 'password', error: 'password_too_long' };
	}

	const role = draft.role ?? 'user';
	if (role !== 'admin' && role !== 'user') return { ok: false, field: 'role', error: 'role_invalid' };

	const locale = draft.locale ?? 'en';
	if (locale !== 'en' && locale !== 'zh') return { ok: false, field: 'locale', error: 'locale_invalid' };

	return {
		ok: true,
		draft: {
			username,
			displayName,
			email,
			password,
			role,
			locale
		}
	};
}

/** Builds a PATCH containing only changed fields. */
export function userPatch(user: User, draft: Partial<UserFormDraft>):
	| { readonly ok: true; readonly patch: UserPatch }
	| { readonly ok: false; readonly field: 'username' | 'display_name' | 'email' | 'password' | 'role' | 'locale' | 'form'; readonly error: UserFieldError } {
	const result = validateUserDraft(draft, false);
	if (!result.ok) return result;
	const patch: { display_name?: string; email?: string; role?: string; locale?: string } = {};
	if (result.draft.displayName !== user.display_name) patch.display_name = result.draft.displayName;
	if (result.draft.email !== (user.email ?? '')) patch.email = result.draft.email;
	if (result.draft.role !== user.role) patch.role = result.draft.role;
	if (result.draft.locale !== user.locale) patch.locale = result.draft.locale;
	if (Object.keys(patch).length === 0) return { ok: false, field: 'form', error: 'no_changes' };
	return { ok: true, patch };
}

export type LibraryFieldError =
	| 'name_required'
	| 'name_too_long'
	| 'name_invalid'
	| 'slug_required'
	| 'slug_too_long'
	| 'slug_invalid'
	| 'no_changes';

export type LibraryDraftResult =
	| { readonly ok: true; readonly name: string; readonly slug: string }
	| { readonly ok: false; readonly field: 'name' | 'slug' | 'form'; readonly error: LibraryFieldError };

/** Mirrors C1's library name and slug rules so obvious mistakes are reported before submitting. */
export function validateLibraryDraft(draft: { readonly name: string; readonly slug: string }): LibraryDraftResult {
	const name = draft.name.trim();
	if (!name) return { ok: false, field: 'name', error: 'name_required' };
	if (encoder.encode(name).length > MAX_LIBRARY_NAME_BYTES) return { ok: false, field: 'name', error: 'name_too_long' };
	if (CONTROL_CHARACTERS.test(name)) return { ok: false, field: 'name', error: 'name_invalid' };
	const slug = draft.slug.trim();
	if (!slug) return { ok: false, field: 'slug', error: 'slug_required' };
	if (slug.length > MAX_LIBRARY_SLUG_LENGTH) return { ok: false, field: 'slug', error: 'slug_too_long' };
	if (!SLUG.test(slug)) return { ok: false, field: 'slug', error: 'slug_invalid' };
	return { ok: true, name, slug };
}

/** Builds a PATCH containing only changed fields. */
export function libraryPatch(library: Library, draft: { readonly name: string; readonly slug: string; readonly icon?: string }):
	| { readonly ok: true; readonly patch: LibraryPatch }
	| { readonly ok: false; readonly field: 'name' | 'slug' | 'form'; readonly error: LibraryFieldError } {
	const result = validateLibraryDraft(draft);
	if (!result.ok) return result;
	const patch: { name?: string; slug?: string; icon?: string } = {};
	if (result.name !== library.name) patch.name = result.name;
	if (result.slug !== library.slug) patch.slug = result.slug;
	if (draft.icon !== undefined && draft.icon !== (library.icon ?? '')) patch.icon = draft.icon;
	if (Object.keys(patch).length === 0) return { ok: false, field: 'form', error: 'no_changes' };
	return { ok: true, patch };
}

/** Suggests a slug from a name; administrators can still edit it. */
export function suggestSlug(name: string): string {
	return name
		.normalize('NFKD')
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, MAX_LIBRARY_SLUG_LENGTH)
		.replace(/-+$/, '');
}

export type TokenPolicy = 'none' | 'optional' | 'required';

export interface ProviderCapabilities {
	readonly token: TokenPolicy;
	readonly baseURL: boolean;
	readonly defaultBaseURL: string | null;
}

const PROVIDERS: Record<string, ProviderCapabilities> = {
	openlibrary: { token: 'none', baseURL: false, defaultBaseURL: null },
	googlebooks: { token: 'optional', baseURL: false, defaultBaseURL: null },
	neodb: { token: 'required', baseURL: true, defaultBaseURL: 'https://neodb.social' },
	hardcover: { token: 'required', baseURL: false, defaultBaseURL: null },
	crossref: { token: 'none', baseURL: false, defaultBaseURL: null },
	openbd: { token: 'none', baseURL: false, defaultBaseURL: null },
	douban: { token: 'none', baseURL: false, defaultBaseURL: null },
	amazon: { token: 'none', baseURL: false, defaultBaseURL: null },
	goodreads: { token: 'none', baseURL: false, defaultBaseURL: null }
};

/** Documents M1's per-provider rules. Unknown providers get the most permissive token choice; the server decides. */
export function providerCapabilities(provider: string): ProviderCapabilities {
	return PROVIDERS[provider] ?? { token: 'optional', baseURL: false, defaultBaseURL: null };
}

/** Editable fields of the "Add provider" dialog; the server defaults unset values. */
export interface ProviderCreateDraft {
	enabled: boolean;
	priority: string;
	baseURL: string;
	token: string;
}

export function providerCreateDraft(defaultPriority: number): ProviderCreateDraft {
	return { enabled: false, priority: String(defaultPriority), baseURL: '', token: '' };
}

export type ProviderCreateResult =
	| { readonly ok: true; readonly input: ProviderCreate }
	| { readonly ok: false; readonly field: 'priority' | 'base_url' | 'token' | 'enabled' | 'form'; readonly error: ProviderFieldError };

/** Builds the create payload for a builtin provider selected in the add dialog. */
export function buildProviderCreate(provider: string, draft: ProviderCreateDraft): ProviderCreateResult {
	const capabilities = providerCapabilities(provider);
	const priorityText = String(draft.priority).trim();
	if (!/^\d{1,5}$/.test(priorityText) || Number(priorityText) > MAX_PROVIDER_PRIORITY) {
		return { ok: false, field: 'priority', error: 'priority_invalid' };
	}
	const input: ProviderCreate = { provider, enabled: draft.enabled, priority: Number(priorityText) };
	if (capabilities.baseURL) {
		const baseURL = draft.baseURL.trim();
		if (baseURL !== '') {
			if (!validBaseURL(baseURL)) return { ok: false, field: 'base_url', error: 'base_url_invalid' };
			input.base_url = baseURL;
		}
	}
	if (capabilities.token !== 'none' && draft.token !== '') {
		const token = draft.token.trim();
		if (!token || encoder.encode(token).length > MAX_PROVIDER_TOKEN_BYTES || /[\r\n\t\u0000]/.test(token)) {
			return { ok: false, field: 'token', error: 'token_invalid' };
		}
		input.api_token = token;
	}
	if (input.enabled && capabilities.token === 'required' && !input.api_token) {
		return { ok: false, field: 'enabled', error: 'enable_requires_token' };
	}
	return { ok: true, input };
}

export interface ProviderDraft {
	enabled: boolean;
	priority: string;
	baseURL: string;
	token: string;
	clearToken: boolean;
}

export function providerDraft(settings: ProviderSettings): ProviderDraft {
	return {
		enabled: settings.enabled,
		priority: String(settings.priority),
		baseURL: settings.base_url ?? '',
		token: '',
		clearToken: false
	};
}

export type ProviderFieldError =
	| 'priority_invalid'
	| 'base_url_invalid'
	| 'token_required'
	| 'token_invalid'
	| 'token_unsupported'
	| 'enable_requires_token'
	| 'no_changes';

export type ProviderPatchResult =
	| { readonly ok: true; readonly patch: ProviderPatch }
	| { readonly ok: false; readonly field: 'priority' | 'base_url' | 'token' | 'enabled' | 'form'; readonly error: ProviderFieldError };

/** Provider priorities are positive whole numbers, lower values first. */
export function validProviderPriority(value: string): boolean {
	const text = String(value).trim();
	if (!/^\d{1,5}$/.test(text)) return false;
	const priority = Number(text);
	return priority >= 1 && priority <= MAX_PROVIDER_PRIORITY;
}

/** Accepts an HTTP(S) origin without credentials, path, query, or fragment, as M1 requires. */
export function validBaseURL(value: string): boolean {
	let url: URL;
	try {
		url = new URL(value);
	} catch {
		return false;
	}
	if (url.protocol !== 'http:' && url.protocol !== 'https:') return false;
	if (url.username || url.password || url.search || url.hash) return false;
	if (url.pathname !== '/' && url.pathname !== '') return false;
	return !/[?#]/.test(value) && !/^[a-z]+:\/\/[^/]+\/./i.test(value);
}

/**
 * Builds a minimal provider PATCH. An omitted token is preserved, explicit null removes
 * it, and an empty base URL restores the provider default.
 */
export function buildProviderPatch(settings: ProviderSettings, draft: ProviderDraft): ProviderPatchResult {
	const capabilities = providerCapabilities(settings.provider);
	const patch: ProviderPatch = {};

	const priorityText = String(draft.priority).trim();
	if (!validProviderPriority(priorityText)) {
		return { ok: false, field: 'priority', error: 'priority_invalid' };
	}
	const priority = Number(priorityText);
	if (priority !== settings.priority) patch.priority = priority;

	if (capabilities.baseURL) {
		const baseURL = draft.baseURL.trim();
		if (baseURL === '') {
			if (settings.base_url !== null) patch.base_url = null;
		} else if (!validBaseURL(baseURL)) {
			return { ok: false, field: 'base_url', error: 'base_url_invalid' };
		} else if (baseURL !== settings.base_url) {
			patch.base_url = baseURL;
		}
	}

	let hasToken = settings.has_token;
	if (capabilities.token === 'none') {
		if (draft.token !== '') return { ok: false, field: 'token', error: 'token_unsupported' };
	} else if (draft.token !== '') {
		const token = draft.token.trim();
		if (!token) return { ok: false, field: 'token', error: 'token_required' };
		if (encoder.encode(token).length > MAX_PROVIDER_TOKEN_BYTES || /[\r\n\t\u0000]/.test(token)) {
			return { ok: false, field: 'token', error: 'token_invalid' };
		}
		patch.api_token = token;
		hasToken = true;
	} else if (draft.clearToken && settings.has_token) {
		patch.api_token = null;
		hasToken = false;
	}

	if (draft.enabled !== settings.enabled) patch.enabled = draft.enabled;
	if (draft.enabled && capabilities.token === 'required' && !hasToken) {
		return { ok: false, field: 'enabled', error: 'enable_requires_token' };
	}

	if (Object.keys(patch).length === 0) return { ok: false, field: 'form', error: 'no_changes' };
	return { ok: true, patch };
}

export const MAX_DICTIONARY_NAME_CHARS = 200;

/** Editable fields of a dictionary provider card or the "Add API" form. The key is write-only. */
export interface DictionaryProviderDraft {
	name: string;
	baseURL: string;
	apiKey: string;
	/** Blank in the "Add API" form lets the server pick a default. */
	priority: string;
}

export type DictionaryFieldError =
	| 'name_required'
	| 'name_too_long'
	| 'base_url_invalid'
	| 'api_key_required'
	| 'api_key_invalid'
	| 'priority_invalid'
	| 'no_changes';

export type DictionaryFieldFailure = { ok: false; field: 'name' | 'base_url' | 'api_key' | 'priority' | 'form'; error: DictionaryFieldError };

export function dictionaryProviderDraft(provider?: DictionaryProvider): DictionaryProviderDraft {
	return { name: provider?.name ?? '', baseURL: provider?.base_url ?? '', apiKey: '', priority: provider ? String(provider.priority) : '' };
}

/** Accepts an absolute HTTP(S) URL (a path prefix is allowed) without credentials, query, or fragment. */
export function validDictionaryURL(value: string): boolean {
	let url: URL;
	try {
		url = new URL(value);
	} catch {
		return false;
	}
	if (url.protocol !== 'http:' && url.protocol !== 'https:') return false;
	return !url.username && !url.password && !/[?#]/.test(value);
}

function dictionaryName(value: string): { ok: true; name: string } | DictionaryFieldFailure {
	const name = value.trim();
	if (!name) return { ok: false, field: 'name', error: 'name_required' };
	if ([...name].length > MAX_DICTIONARY_NAME_CHARS) {
		return { ok: false, field: 'name', error: 'name_too_long' };
	}
	return { ok: true, name };
}

function dictionaryAddress(value: string): { ok: true; baseURL: string } | DictionaryFieldFailure {
	const baseURL = value.trim();
	if (!validDictionaryURL(baseURL)) return { ok: false, field: 'base_url', error: 'base_url_invalid' };
	return { ok: true, baseURL };
}

/** Returns the trimmed key ('' when blank) or a validation failure. */
function dictionaryKey(value: string): { ok: true; key: string } | DictionaryFieldFailure {
	const key = value.trim();
	if (encoder.encode(key).length > MAX_PROVIDER_TOKEN_BYTES || /[\r\n\t\u0000]/.test(key)) {
		return { ok: false, field: 'api_key', error: 'api_key_invalid' };
	}
	return { ok: true, key };
}

/** Parses a priority input (lower values are asked first). */
export function parseDictionaryPriority(value: string | number): number | null {
	const text = String(value).trim();
	if (!/^\d{1,5}$/.test(text) || Number(text) > MAX_PROVIDER_PRIORITY) return null;
	return Number(text);
}

/** Validates the add form. Custom adapters need a name and address; built-in adapters need a key. */
export function buildDictionaryProviderInput(
	draft: DictionaryProviderDraft,
	kind: DictionaryProviderKind = 'custom'
): { ok: true; input: DictionaryProviderInput } | DictionaryFieldFailure {
	const input: DictionaryProviderInput = { kind };
	if (kind === 'custom') {
		const name = dictionaryName(draft.name);
		if (!name.ok) return name;
		const address = dictionaryAddress(draft.baseURL);
		if (!address.ok) return address;
		input.name = name.name;
		input.base_url = address.baseURL;
	}
	const key = dictionaryKey(draft.apiKey);
	if (!key.ok) return key;
	if (kind !== 'custom' && !key.key) return { ok: false, field: 'api_key', error: 'api_key_required' };
	if (key.key) input.api_key = key.key;
	if (draft.priority.trim()) {
		const priority = parseDictionaryPriority(draft.priority);
		if (priority === null) return { ok: false, field: 'priority', error: 'priority_invalid' };
		input.priority = priority;
	}
	return { ok: true, input };
}

/**
 * Builds a minimal PATCH from a provider card. Presets only send a typed key and a changed
 * priority; custom providers also send a changed name or address. A blank key keeps the saved one.
 */
export function buildDictionaryProviderPatch(
	provider: DictionaryProvider,
	draft: DictionaryProviderDraft
): { ok: true; patch: DictionaryProviderPatch } | DictionaryFieldFailure {
	const patch: DictionaryProviderPatch = {};
	if (!provider.preset) {
		const name = dictionaryName(draft.name);
		if (!name.ok) return name;
		if (name.name !== provider.name) patch.name = name.name;
		const address = dictionaryAddress(draft.baseURL);
		if (!address.ok) return address;
		if (address.baseURL !== provider.base_url) patch.base_url = address.baseURL;
	}
	const priority = parseDictionaryPriority(draft.priority);
	if (priority === null) return { ok: false, field: 'priority', error: 'priority_invalid' };
	if (priority !== provider.priority) patch.priority = priority;
	const key = dictionaryKey(draft.apiKey);
	if (!key.ok) return key;
	if (key.key) patch.api_key = key.key;

	if (Object.keys(patch).length === 0) {
		if (provider.preset && !provider.has_api_key) return { ok: false, field: 'api_key', error: 'api_key_required' };
		return { ok: false, field: 'form', error: 'no_changes' };
	}
	return { ok: true, patch };
}

export type DictionaryProviderState = 'enabled' | 'needs_key' | 'needs_config' | 'needs_test' | 'disabled';

export function dictionaryProviderState(provider: DictionaryProvider): DictionaryProviderState {
	if (provider.preset && !provider.has_api_key) return 'needs_key';
	if (!provider.preset && !provider.base_url) return 'needs_config';
	if (!provider.verified) return 'needs_test';
	return provider.enabled ? 'enabled' : 'disabled';
}

export function dictionaryFieldErrorKey(error: DictionaryFieldError): string {
	return `admin.dictionaries.error.${error}`;
}

export type AdminAction =
	| 'load'
	| 'save_dictionary'
	| 'test_dictionary'
	| 'delete_dictionary'
	| 'clear_dictionary_cache'
	| 'more'
	| 'save_library'
	| 'delete_library'
	| 'load_access'
	| 'grant'
	| 'revoke'
	| 'load_hidden'
	| 'hide'
	| 'unhide'
	| 'upload'
	| 'load_libraries'
	| 'save_provider'
	| 'create_provider'
	| 'delete_provider'
	| 'run_job'
	| 'create'
	| 'update'
	| 'reset'
	| 'delete';

/** Maps a failed administrator request to a localized message key without echoing server text. */
export function adminErrorKey(error: unknown, action: AdminAction): string {
	if (!(error instanceof ApiError)) return 'admin.error.connection';
	switch (error.status) {
		case 401:
			return 'admin.error.session';
		case 403:
			return 'admin.error.forbidden';
		case 404:
			switch (action) {
				case 'save_library':
				case 'delete_library':
				case 'load_access':
					return 'admin.error.library_missing';
				case 'grant':
				case 'revoke':
					return 'admin.error.grant_not_found';
				case 'load_hidden':
				case 'update':
				case 'reset':
				case 'delete':
					return 'admin.error.user_not_found';
				case 'hide':
				case 'unhide':
					return 'admin.error.hide_not_found';
				case 'upload':
					return 'admin.error.upload_library_missing';
				case 'save_provider':
				case 'create_provider':
				case 'delete_provider':
					return 'admin.error.provider_unknown';
				case 'run_job':
					return 'admin.error.job_unsupported';
				case 'save_dictionary':
				case 'test_dictionary':
				case 'delete_dictionary':
					return 'admin.dictionaries.error.not_found';
				default:
					return 'admin.error.not_found';
			}
		case 409:
			if (action === 'create_provider') return 'admin.providers.error.exists';
			if (action === 'test_dictionary') return 'admin.dictionaries.error.missing_config';
			if (action === 'save_library') return 'admin.error.library_conflict';
			if (action === 'delete_library') return 'admin.error.library_delete_conflict';
			if (action === 'run_job') return 'admin.error.job_running';
			if (action === 'create' || action === 'update' || action === 'reset' || action === 'delete') return 'ux8.conflict';
			return 'admin.error.conflict';
		case 400:
		case 422:
			switch (action) {
				case 'more':
					return 'admin.error.stale_cursor';
				case 'save_library':
					return 'admin.error.library_invalid';
				case 'grant':
					return 'admin.error.grant_invalid';
				case 'upload':
					return 'admin.error.upload_invalid';
				case 'save_provider':
				case 'create_provider':
					return 'admin.error.provider_invalid';
				case 'save_dictionary':
					return 'admin.dictionaries.error.invalid';
				default:
					return 'admin.error.invalid';
			}
		case 413:
			return action === 'upload' ? 'admin.error.upload_too_large' : 'admin.error.invalid';
		case 502:
			if (action === 'test_dictionary') return 'admin.dictionaries.error.unreachable';
			return action === 'save_provider' || action === 'create_provider' ? 'admin.error.provider_failed' : 'admin.error.api';
		case 503:
			if (action === 'upload') return 'admin.error.importer_stopped';
			if (action === 'run_job') return 'admin.error.maintenance_stopped';
			return 'admin.error.unavailable';
		default:
			return 'admin.error.api';
	}
}

export function libraryFieldErrorKey(error: LibraryFieldError): string {
	return `admin.libraries.error.${error}`;
}

export function providerFieldErrorKey(error: ProviderFieldError): string {
	return `admin.providers.error.${error}`;
}
