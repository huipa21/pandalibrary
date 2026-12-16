import { api, toApiError } from '#lib/api/client.js';

export interface BackupMedia {
	entries: number;
	bytes: number;
	linked: boolean;
	parts: number;
	part_size: number;
}

export interface Backup {
	name: string;
	set?: string;
	size_bytes: number;
	created_at: string;
	encrypted: boolean;
	media?: BackupMedia | null;
}

export type ProgressState = 'idle' | 'running' | 'completed' | 'failed';

export interface BackupProgress {
	operation?: 'create' | 'restore';
	state: ProgressState;
	phase?: string;
	package?: 'database' | 'media';
	percent: number;
	entries_done: number;
	entries_total: number;
	bytes_done: number;
	bytes_total: number;
	current?: string;
	set?: string;
	started_at?: string;
	finished_at?: string;
	error?: 'busy' | 'passphrase' | 'invalid' | 'failed';
	backup?: Backup | null;
}

export interface BackupList {
	backups: Backup[];
	restore_pending: boolean;
	restore_kind?: 'database' | 'full';
	restore_error?: string;
	/** Set when the previous startup rejected the staged restore; the server runs on the current data. */
	restore_failed_at?: string;
	progress: BackupProgress;
}

export interface ApplyResult {
	status: 'restarting';
	restart_in_seconds: number;
	restart_at: string;
}

export interface StagedRestore {
	status: 'staged';
	kind: 'database' | 'full';
	set?: string;
	missing: number;
	total: number;
	restore_pending: boolean;
	restart_required: boolean;
}

export interface MediaRestore {
	status: 'media_staged';
	added: number;
	skipped: number;
	restore_pending: boolean;
}

export function listBackups(signal?: AbortSignal): Promise<BackupList> {
	return api.request('/admin/backups', { signal });
}

/** Starts a backup; the server answers 202 and reports progress through listBackups. */
export async function startBackup(passphrase: string): Promise<void> {
	await api.request('/admin/backups', { method: 'POST', body: { passphrase } });
}

export function backupDownloadPath(name: string): string {
	return `/api/v1/admin/backups/${encodeURIComponent(name)}`;
}

/** part 0 (or omitted) streams the whole media snapshot. */
export function mediaDownloadPath(set: string, part = 0): string {
	const base = `/api/v1/admin/backups/media/${encodeURIComponent(set)}`;
	return part > 0 ? `${base}?part=${part}` : base;
}

export function deleteBackup(name: string): Promise<void> {
	return api.request(`/admin/backups/${encodeURIComponent(name)}`, { method: 'DELETE' });
}

export async function restoreBackup(
	source: string | File,
	passphrase: string,
	kind: 'database' | 'media' = 'database'
): Promise<StagedRestore | MediaRestore> {
	if (typeof source === 'string') {
		return api.request<StagedRestore>('/admin/backups/restore', {
			method: 'POST', body: { name: source, confirm: true, passphrase }
		});
	}
	const form = new FormData();
	form.append('confirm', 'true');
	form.append('kind', kind);
	if (kind === 'database') form.append('passphrase', passphrase);
	form.append('file', source, source.name);
	const response = await fetch('/api/v1/admin/backups/restore', { method: 'POST', body: form });
	if (!response.ok) throw await toApiError(response);
	return (await response.json()) as StagedRestore | MediaRestore;
}

/** Schedules the staged restore; the server answers 202 and restarts after `restartInSeconds`. */
export function applyRestore(restartInSeconds?: number, signal?: AbortSignal): Promise<ApplyResult> {
	const body: Record<string, number> = {};
	if (restartInSeconds !== undefined) body.restart_in_seconds = restartInSeconds;
	return api.request<ApplyResult>('/admin/backups/apply', { method: 'POST', body, signal });
}

/** Cancels the staged restore and closes restore-driven maintenance mode. */
export function cancelRestore(signal?: AbortSignal): Promise<void> {
	return api.request('/admin/backups/restore', { method: 'DELETE', signal });
}

export function setMaintenance(
	enabled: boolean,
	signal?: AbortSignal
): Promise<{ maintenance: { enabled: boolean } }> {
	return api.request('/admin/site/maintenance', { method: 'PUT', body: { enabled }, signal });
}

/** Media volumes are plain `.tar` parts; database archives end in `.tar.gz.age`. */
export function isMediaFile(name: string): boolean {
	const lower = name.toLowerCase();
	return lower.endsWith('.tar') && !lower.endsWith('.tar.gz');
}

/** `full-20261215-055447-<hash>.tar.gz.age` becomes `full-20261215-055447`. */
export function backupDisplayName(name: string): string {
	const short = name.replace(/-[0-9a-f]{32}(?:-media)?(?:-part\d+-of\d+)?\.tar(?:\.gz)?(?:\.age)?$/, '');
	return short || name;
}
