import type { DictionaryDirection } from '#lib/dictionary/types.js';
import type { LibraryMember, UserDeletionWarning } from '#lib/libraries/types.js';

export type { Library, Page } from '#lib/catalog/types.js';
export type {
	LibraryDetail,
	LibraryMember,
	LibraryRole,
	OwnedLibrary,
	UserDeletionWarning
} from '#lib/libraries/types.js';

/** A membership grant; administrators and library owners receive the same shape. */
export type AccessEntry = LibraryMember;

/** UX8 user account visible to administrators. */
export interface User {
	readonly id: number;
	readonly username: string;
	readonly display_name: string;
	readonly email?: string;
	readonly role: 'admin' | 'user';
	readonly locale: 'en' | 'zh';
	readonly disabled: boolean;
	readonly must_change_password: boolean;
	readonly created_at: string;
	readonly updated_at: string;
}

/** Omitted fields are unchanged. */
export interface UserPatch {
	readonly display_name?: string;
	readonly email?: string;
	readonly role?: string;
	readonly locale?: string;
	readonly disabled?: boolean;
}

/** One account's pre-deletion warning payload from the admin user detail endpoint. */
export interface AdminUserDetail extends User, UserDeletionWarning {}

/** Omitted fields are unchanged; an empty icon restores the automatic icon. */
export interface LibraryPatch {
	readonly name?: string;
	readonly slug?: string;
	readonly icon?: string;
}

export type ImportStatus = 'pending' | 'processing' | 'imported' | 'duplicate' | 'failed';

/** I1 import job. `error` is already sanitized by the server. */
export interface ImportJob {
	readonly id: number;
	readonly source: string;
	readonly library_id: number;
	readonly user_id: number | null;
	readonly uploaded_by: string | null;
	readonly original_name: string;
	readonly sha256: string | null;
	readonly status: string;
	readonly error: string | null;
	readonly book_id: number | null;
	readonly book_title: string | null;
	readonly book_deleted: boolean;
	readonly duplicate_of_book_id: number | null;
	readonly created_at: string;
	readonly finished_at: string | null;
}

/** M1 provider settings. Tokens are write-only and never returned. */
export interface ProviderSettings {
	readonly provider: string;
	readonly enabled: boolean;
	readonly priority: number;
	readonly base_url: string | null;
	readonly has_token: boolean;
	readonly updated_at: string;
}

/** A builtin provider administrators can add back after removing it. */
export interface ProviderCatalogEntry {
	readonly provider: string;
	readonly default_priority: number;
}

/** Adds a builtin provider; omitted fields start from the builtin defaults. */
export interface ProviderCreate {
	provider: string;
	enabled: boolean;
	priority?: number;
	base_url?: string | null;
	api_token?: string | null;
}

/** Provider settings plus the addable builtin catalog. */
export interface ProviderList {
	readonly providers: ProviderSettings[];
	readonly catalog: ProviderCatalogEntry[];
}

/** Omitted fields are preserved; `api_token: null` removes the token and `base_url: null` restores the default. */
export interface ProviderPatch {
	enabled?: boolean;
	priority?: number;
	base_url?: string | null;
	api_token?: string | null;
}

/** Administrator-tunable metadata lookup and cover behaviour. */
export interface MetadataSettings {
	readonly version: number;
	readonly auto_complete: boolean;
	readonly prefetch_cover: boolean;
	readonly proxy: string;
	readonly cover_user_agent: string;
	readonly cover_referer: string;
	readonly cover_hosts: Record<string, string[]>;
}

/** Outcome of one provider reachability stage: network, lookup, or cover. */
export interface StageResult {
	readonly ok: boolean;
	readonly code: string;
	readonly rtt_ms: number;
}

/** Reachability report for a single metadata provider. */
export interface SourceCheck {
	readonly provider: string;
	readonly network: StageResult;
	readonly lookup: StageResult;
	readonly cover: StageResult;
	readonly recommended: boolean;
	readonly recommended_priority: number;
	readonly error_code: string;
}

/** Aggregate result of a batched provider reachability check. */
export interface CheckReport {
	readonly providers: SourceCheck[];
	readonly generated_at: number;
	readonly settings_hash: string;
}

export type DictionaryProviderKind = 'mw-collegiate' | 'mw-thesaurus' | 'custom';

/** A code-supported dictionary provider that an administrator can add. */
export interface DictionaryProviderCatalogEntry {
	readonly kind: DictionaryProviderKind;
	readonly name: string;
	readonly default_priority: number;
	readonly preset: boolean;
	readonly signup_url?: string;
	readonly requires_api_key: boolean;
	readonly directions: readonly DictionaryDirection[];
}

/** An online dictionary provider. The API key is write-only and never returned. */
export interface DictionaryProvider {
	readonly id: number;
	readonly kind: DictionaryProviderKind;
	readonly name: string;
	readonly preset: boolean;
	readonly signup_url?: string;
	readonly base_url: string | null;
	readonly has_api_key: boolean;
	readonly enabled: boolean;
	/** True only after a successful status and lookup test. */
	readonly verified: boolean;
	readonly priority: number;
	readonly directions: readonly DictionaryDirection[];
	/** Number of successful lookup responses cached for this provider. */
	readonly cached_words: number;
	readonly updated_at: string;
}

export interface DictionaryProviderList {
	providers: DictionaryProvider[];
	catalog: DictionaryProviderCatalogEntry[];
	cache_entries: number;
}

/** Adds a code-supported catalog provider. Custom providers are not accepted. */
export interface DictionaryProviderInput {
	kind: DictionaryProviderKind;
	api_key?: string;
	priority?: number;
}

/** Omitted fields are preserved; `api_key: null` removes the key. Presets accept only api_key/enabled/priority. */
export interface DictionaryProviderPatch {
	name?: string;
	base_url?: string;
	api_key?: string | null;
	enabled?: boolean;
	priority?: number;
}

export type MaintenanceStatus = 'idle' | 'accepted' | 'running' | 'completed' | 'error';

export interface MaintenanceRun {
	readonly id: string;
	readonly status: string;
	readonly accepted_at: string;
	readonly started_at?: string;
	readonly completed_at?: string;
}

/** J1 maintenance job. Status is in-memory and resets when the server restarts. */
export interface MaintenanceJob {
	readonly name: string;
	readonly schedule: string;
	readonly status: string;
	readonly last_run: MaintenanceRun | null;
}
