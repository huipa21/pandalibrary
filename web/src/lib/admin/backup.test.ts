import { afterEach, expect, it, vi } from 'vitest';
import { api, ApiError } from '#lib/api/client.js';
import {
	applyRestore,
	backupDisplayName,
	backupDownloadPath,
	cancelRestore,
	deleteBackup,
	isMediaFile,
	listBackups,
	mediaDownloadPath,
	restoreBackup,
	setMaintenance,
	startBackup
} from './backup.js';

const passphrase = 'correct horse battery staple';
const backup = {
	name: 'full-20261215-055447-0123456789abcdef0123456789abcdef.tar.gz.age',
	set: '0123456789abcdef0123456789abcdef',
	size_bytes: 1024,
	created_at: '2026-11-12T00:00:00Z',
	encrypted: true,
	media: { entries: 3, bytes: 4096, linked: true, parts: 2, part_size: 512 << 20 }
};
const progress = {
	state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0
};
const listing = { backups: [backup], restore_pending: false, progress };

afterEach(() => vi.restoreAllMocks());

it('starts an asynchronous backup and lists progress', async () => {
	const request = vi.spyOn(api, 'request').mockResolvedValue({ status: 'accepted' });
	await expect(startBackup(passphrase)).resolves.toBeUndefined();
	expect(request).toHaveBeenLastCalledWith('/admin/backups', { method: 'POST', body: { passphrase } });
	request.mockResolvedValue(listing);
	await expect(listBackups()).resolves.toEqual(listing);
	request.mockResolvedValue(undefined);
	await deleteBackup(backup.name);
	expect(request).toHaveBeenLastCalledWith(`/admin/backups/${encodeURIComponent(backup.name)}`, { method: 'DELETE' });
});

it('derives download paths and short names', () => {
	expect(backupDownloadPath('name with space.tar.gz.age')).toBe(
		'/api/v1/admin/backups/name%20with%20space.tar.gz.age'
	);
	expect(mediaDownloadPath(backup.set)).toBe(`/api/v1/admin/backups/media/${backup.set}`);
	expect(mediaDownloadPath(backup.set, 2)).toBe(`/api/v1/admin/backups/media/${backup.set}?part=2`);
	expect(backupDisplayName(backup.name)).toBe('full-20261215-055447');
	expect(backupDisplayName('full-20260101-000000-0123456789abcdef0123456789abcdef-media.tar')).toBe(
		'full-20260101-000000'
	);
	expect(backupDisplayName('unexpected')).toBe('unexpected');
	expect(isMediaFile('full-20260101-000000-ab-media-part002-of003.tar')).toBe(true);
	expect(isMediaFile('full-20260101-000000-ab.tar.gz.age')).toBe(false);
});

it('restores a saved archive with JSON and a volume as multipart', async () => {
	const request = vi.spyOn(api, 'request').mockResolvedValue({
		status: 'staged', kind: 'database', missing: 0, total: 2, restore_pending: true, restart_required: true
	});
	await expect(restoreBackup(backup.name, passphrase)).resolves.toMatchObject({ status: 'staged' });
	expect(request).toHaveBeenLastCalledWith('/admin/backups/restore', {
		method: 'POST', body: { name: backup.name, confirm: true, passphrase }
	});
});

it('applies and cancels the staged restore and toggles maintenance mode', async () => {
	const request = vi.spyOn(api, 'request').mockResolvedValue({
		status: 'restarting', restart_in_seconds: 30, restart_at: '2026-12-16T00:00:00Z'
	});
	await expect(applyRestore()).resolves.toMatchObject({ status: 'restarting', restart_in_seconds: 30 });
	expect(request).toHaveBeenLastCalledWith('/admin/backups/apply', { method: 'POST', body: {} });
	await applyRestore(45);
	expect(request).toHaveBeenLastCalledWith('/admin/backups/apply', {
		method: 'POST', body: { restart_in_seconds: 45 }
	});
	request.mockResolvedValue(undefined);
	await expect(cancelRestore()).resolves.toBeUndefined();
	expect(request).toHaveBeenLastCalledWith('/admin/backups/restore', { method: 'DELETE' });
	request.mockResolvedValue({ maintenance: { enabled: true } });
	await expect(setMaintenance(true)).resolves.toEqual({ maintenance: { enabled: true } });
	expect(request).toHaveBeenLastCalledWith('/admin/site/maintenance', {
		method: 'PUT', body: { enabled: true }
	});
});

it('uploads database archives and media volumes as multipart', async () => {
	const fetcher = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(JSON.stringify({
		status: 'media_staged', added: 7, skipped: 1, restore_pending: false
	}), { status: 202 }));

	const database = new File(['backup'], 'saved.tar.gz.age');
	await expect(restoreBackup(database, passphrase, 'database')).resolves.toMatchObject({ status: 'media_staged' });
	let form = fetcher.mock.calls[0][1]?.body as FormData;
	expect(fetcher.mock.calls[0][0]).toBe('/api/v1/admin/backups/restore');
	expect(fetcher.mock.calls[0][1]?.method).toBe('POST');
	expect(fetcher.mock.calls[0][1]?.headers).toBeUndefined();
	expect([...form.keys()]).toEqual(['confirm', 'kind', 'passphrase', 'file']);
	expect(form.get('confirm')).toBe('true');
	expect(form.get('kind')).toBe('database');
	expect(form.get('passphrase')).toBe(passphrase);
	expect((form.get('file') as File).name).toBe(database.name);

	const volume = new File(['media'], 'full-20260101-000000-ab-media-part001-of002.tar');
	await restoreBackup(volume, '', 'media');
	form = fetcher.mock.calls[1][1]?.body as FormData;
	expect([...form.keys()]).toEqual(['confirm', 'kind', 'file']);
	expect(form.get('kind')).toBe('media');
	expect(form.has('passphrase')).toBe(false);

	fetcher.mockResolvedValue(new Response(JSON.stringify({ status: 400, detail: 'Invalid archive' }), {
		status: 400, headers: { 'content-type': 'application/problem+json' }
	}));
	await expect(restoreBackup(database, passphrase, 'database')).rejects.toBeInstanceOf(ApiError);
});
