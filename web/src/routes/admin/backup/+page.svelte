<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { ApiError } from '#lib/api/client.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import BackupPassphraseDialog from '#lib/admin/BackupPassphraseDialog.svelte';
	import {
		backupDisplayName,
		backupDownloadPath,
		deleteBackup,
		isMediaFile,
		listBackups,
		mediaDownloadPath,
		restoreBackup,
		startBackup,
		type Backup,
		type BackupList,
		type BackupProgress,
		type ProgressState
	} from '#lib/admin/backup.js';
	import { adminErrorKey } from '#lib/admin/form.js';
	import { formatTimestamp } from '#lib/admin/jobs.js';
	import { BoundedPoller } from '#lib/admin/poller.js';
	import { panelClass, primaryButton, warningBox } from '#lib/admin/ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, helpControlClass, iconControlClass, primaryIconControlClass } from '#lib/catalog/filter-styles.js';
	import { translate } from '#lib/paging/translate.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import HelpPopover from '#lib/ui/HelpPopover.svelte';
	import ProgressBar from '#lib/ui/ProgressBar.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { formatBytes } from '#lib/upload/queue.svelte.js';

	const chip = 'rounded-full border border-slate-200 px-2 py-0.5 text-xs text-slate-600';

	let backups = $state<Backup[]>([]);
	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let loadError = $state<unknown>(null);
	let error = $state('');
	let pending = $state(false);
	let restoreError = $state('');
	let progress = $state<BackupProgress>({
		state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0
	});
	let busy = $state(false);
	let dialog = $state<'create' | 'restore' | null>(null);
	let restoreTarget = $state<string | null>(null);
	let restoreFiles = $state<File[] | null>(null);
	let restoreStatus = $state('');
	let dialogError = $state('');
	let fileInput = $state<HTMLInputElement | null>(null);
	let mediaTarget = $state<Backup | null>(null);

	const creating = $derived(progress.state === 'running' && progress.operation === 'create');
	const blocked = $derived(busy || creating || pending || status !== 'ready');
	const phaseText = $derived(phaseLabel(progress.phase));
	const restoreLabel = $derived.by(() => {
		if (restoreTarget) return restoreTarget;
		if (!restoreFiles?.length) return '';
		if (restoreFiles.length === 1) return restoreFiles[0].name;
		return m['admin.backup.restore_files']({ count: restoreFiles.length });
	});
	const restoreEncrypted = $derived.by(() => {
		if (restoreTarget) return backups.find((backup) => backup.name === restoreTarget)?.encrypted ?? true;
		return (restoreFiles ?? []).some((file) => !isMediaFile(file.name));
	});
	const mediaParts = $derived.by(() => {
		const media = mediaTarget?.media;
		if (!media || media.parts < 1) return [];
		const parts: { number: number; size: number }[] = [];
		for (let number = 1; number <= media.parts; number++) {
			const size = number < media.parts
				? media.part_size
				: Math.max(0, media.bytes - media.part_size * (media.parts - 1));
			parts.push({ number, size });
		}
		return parts;
	});

	let lastState: ProgressState | null = null;

	const poller = new BoundedPoller(
		async () => {
			try {
				return await refresh();
			} catch {
				return false;
			}
		},
		{ intervalMs: 1500, maxTicks: 7200 }
	);

	onMount(() => {
		const controller = new AbortController();
		void load(controller.signal);
		return () => {
			controller.abort();
			poller.stop();
		};
	});

	function phaseLabel(phase: string | undefined): string {
		switch (phase) {
			case 'snapshotting':
				return m['admin.backup.progress_phase_snapshotting']();
			case 'linking':
				return m['admin.backup.progress_phase_linking']();
			case 'packaging':
				return m['admin.backup.progress_phase_packaging']();
			case 'verifying':
				return m['admin.backup.progress_phase_verifying']();
			case 'publishing':
				return m['admin.backup.progress_phase_publishing']();
			case 'receiving':
				return m['admin.backup.progress_phase_receiving']();
			case 'restoring':
				return m['admin.backup.progress_phase_restoring']();
			default:
				return m['admin.backup.progress_phase_preparing']();
		}
	}

	function apply(result: BackupList) {
		backups = result.backups;
		pending = result.restore_pending;
		restoreError = result.restore_error ?? '';
		progress = result.progress;
	}

	async function load(signal?: AbortSignal) {
		status = 'loading';
		loadError = null;
		try {
			const result = await listBackups(signal);
			apply(result);
			status = 'ready';
			lastState = progress.state;
			if (progress.state === 'running') poller.start();
		} catch (cause) {
			if (signal?.aborted) return;
			loadError = cause;
			status = 'error';
		}
	}

	async function refresh(): Promise<boolean> {
		const result = await listBackups();
		apply(result);
		if (lastState === 'running' && progress.state === 'completed' && progress.operation === 'create') {
			const created = progress.backup;
			if (created) pushToast({ kind: 'success', message: m['admin.backup.created']({ name: created.name }) });
		}
		if (lastState === 'running' && progress.state === 'failed') {
			error = progressFailure(progress.error);
		}
		lastState = progress.state;
		return progress.state === 'running';
	}

	function progressFailure(kind: BackupProgress['error']): string {
		switch (kind) {
			case 'busy':
				return m['admin.backup.conflict']();
			case 'passphrase':
				return m['admin.backup.passphrase_error']();
			case 'invalid':
				return m['admin.backup.invalid']();
			default:
				return m['admin.backup.create_failed']();
		}
	}

	function failure(cause: unknown): string {
		if (cause instanceof ApiError) {
			if (cause.status === 400 && cause.message.startsWith('Backup passphrase')) {
				return m['admin.backup.passphrase_error']();
			}
			if (cause.status === 400 || cause.status === 422) return m['admin.backup.invalid']();
			if (cause.status === 409) return m['admin.backup.conflict']();
			if (cause.status === 413) return m['admin.backup.too_large']();
		}
		return translate(adminErrorKey(cause, 'load'));
	}

	function openCreate() {
		if (blocked) return;
		dialogError = '';
		dialog = 'create';
	}

	async function submitCreate(passphrase: string) {
		if (busy) return;
		busy = true;
		dialogError = '';
		error = '';
		try {
			await startBackup(passphrase);
			dialog = null;
			lastState = 'running';
			poller.start();
			void refresh();
		} catch (cause) {
			dialogError = failure(cause);
		} finally {
			busy = false;
		}
	}

	async function beginRestore(source: string | File[]) {
		if (blocked) return;
		const label = typeof source === 'string'
			? source
			: source.length === 1
				? source[0].name
				: m['admin.backup.restore_files']({ count: source.length });
		if (!(await confirmAction(m['admin.backup.restore_confirm']({ name: label })))) return;
		if (blocked) return;
		restoreTarget = typeof source === 'string' ? source : null;
		restoreFiles = typeof source === 'string' ? null : source;
		dialogError = '';
		dialog = 'restore';
	}

	function pickFiles(event: Event & { currentTarget: HTMLInputElement }) {
		const input = event.currentTarget;
		const picked = [...(input.files ?? [])];
		input.value = '';
		error = '';
		if (!picked.length) return;
		const invalid = picked.some((file) =>
			file.size === 0 ||
			!(file.name.endsWith('.tar.gz') || file.name.endsWith('.age') || isMediaFile(file.name)));
		if (invalid) {
			error = m['admin.backup.file_required']();
			return;
		}
		void beginRestore(picked);
	}

	async function remove(backup: Backup) {
		if (blocked) return;
		const message = backup.media
			? m['admin.backup.delete_pair_confirm']({ name: backup.name })
			: m['admin.backup.delete_confirm']({ name: backup.name });
		if (!(await confirmAction(message))) return;
		if (blocked) return;
		busy = true;
		error = '';
		try {
			await deleteBackup(backup.name);
			backups = backups.filter((item) => item.name !== backup.name);
			pushToast({ kind: 'success', message: m['admin.backup.deleted']({ name: backup.name }) });
		} catch (cause) {
			error = failure(cause);
		} finally {
			busy = false;
		}
	}

	async function submitRestore(passphrase: string) {
		if (busy || (!restoreTarget && !restoreFiles)) return;
		busy = true;
		dialogError = '';
		error = '';
		restoreStatus = '';
		try {
			if (restoreTarget) {
				const result = await restoreBackup(restoreTarget, passphrase);
				if (result.status === 'staged') {
					pending = true;
					if (result.missing > 0) {
						dialogError = m['admin.backup.restore_missing']({ missing: result.missing, total: result.total });
					} else {
						finishDialog();
					}
				}
			} else if (restoreFiles) {
				const database = restoreFiles.filter((file) => !isMediaFile(file.name));
				const media = restoreFiles.filter((file) => isMediaFile(file.name));
				let missing = 0;
				let total = 0;
				for (const file of database) {
					restoreStatus = m['admin.backup.progress_phase_receiving']();
					const result = await restoreBackup(file, passphrase, 'database');
					if (result.status === 'staged') {
						pending = true;
						missing += result.missing;
						total = result.total;
					}
				}
				let added = 0;
				let skipped = 0;
				for (const [index, file] of media.entries()) {
					restoreStatus = m['admin.backup.restore_part_progress']({ done: index + 1, total: media.length });
					const result = await restoreBackup(file, '', 'media');
					if (result.status === 'media_staged') {
						added += result.added;
						skipped += result.skipped;
					}
				}
				if (media.length > 0 && database.length === 0) {
					pushToast({ kind: 'success', message: m['admin.backup.restore_media_summary']({ added, skipped }) });
				}
				if (missing > 0) {
					dialogError = m['admin.backup.restore_missing']({ missing, total });
				} else if (database.length > 0 || media.length > 0) {
					finishDialog();
				} else {
					dialogError = m['admin.backup.file_required']();
				}
			}
			restoreStatus = '';
			await load();
		} catch (cause) {
			dialogError = failure(cause);
		} finally {
			busy = false;
			restoreStatus = '';
		}
	}

	function closeDialog() {
		if (busy) return;
		finishDialog();
	}

	function finishDialog() {
		dialog = null;
		restoreTarget = null;
		restoreFiles = null;
		dialogError = '';
		restoreStatus = '';
	}

	function downloadAll() {
		const set = mediaTarget?.set;
		if (!set) return;
		mediaParts.forEach((part, index) => {
			window.setTimeout(() => {
				const anchor = document.createElement('a');
				anchor.href = mediaDownloadPath(set, part.number);
				anchor.download = '';
				document.body.appendChild(anchor);
				anchor.click();
				anchor.remove();
			}, index * 250);
		});
	}

	function restoreStatusText(): string {
		if (restoreStatus) return restoreStatus;
		if (!busy || progress.operation !== 'restore') return '';
		return `${phaseText} ${progress.percent}%`;
	}
</script>

<svelte:head>
	<title>{m['admin.tabs.backup']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-8" aria-labelledby="backup-heading">
	<h1 id="backup-heading" class="sr-only">{m['admin.tabs.backup']()}</h1>

	<section class={panelClass} aria-labelledby="saved-backups-heading" aria-busy={busy || status === 'loading'}>
		<div class="flex flex-wrap items-center justify-between gap-2">
			<h2 id="saved-backups-heading" class="text-xl font-semibold">{m['admin.backup.saved']()}</h2>
			<div class="ml-auto flex items-center gap-2">
				<HelpPopover popoverId="backup-help" label={m['admin.backup.saved']()}>
					{#snippet trigger({ expanded, controls, toggle })}
						<button
							type="button"
							class={helpControlClass}
							aria-label={m['admin.backup.saved']()}
							title={m['admin.backup.saved']()}
							aria-expanded={expanded}
							aria-controls={controls}
							onclick={toggle}
						>
							<Icon name="info" class={controlIconClass} />
						</button>
					{/snippet}
					<p>{m['admin.backup.description']()}</p>
					<p>{m['admin.backup.warning']()}</p>
					<p>{m['admin.backup.restore_help']()}</p>
					<p class="text-slate-500">{m['admin.backup.file_label']()}</p>
				</HelpPopover>
				<button
					type="button"
					class={iconControlClass}
					aria-label={m['admin.imports.refresh']()}
					title={m['admin.imports.refresh']()}
					disabled={busy || status === 'loading'}
					onclick={() => load()}
				>
					<Icon name="refresh" class={controlIconClass} />
				</button>
				<button
					type="button"
					class={iconControlClass}
					aria-label={m['admin.backup.upload']()}
					title={m['admin.backup.upload']()}
					disabled={blocked}
					onclick={() => fileInput?.click()}
				>
					<Icon name="upload" class={controlIconClass} />
				</button>
				<input
					bind:this={fileInput}
					class="sr-only"
					type="file"
					accept=".tar.gz,.age,.tar"
					multiple
					tabindex="-1"
					aria-hidden="true"
					disabled={blocked}
					onchange={pickFiles}
				/>
				<button
					type="button"
					class={primaryIconControlClass}
					aria-label={m['admin.backup.create']()}
					title={m['admin.backup.create']()}
					disabled={blocked}
					onclick={openCreate}
				>
					<Icon name="plus" class={controlIconClass} />
				</button>
			</div>
		</div>

		{#if error}<AdminAlert message={error} />{/if}
		{#if pending}
			<p class={warningBox} role="status">
				{m['admin.backup.staged']()}
				{#if restoreError}<span class="mt-1 block">{restoreError}</span>{/if}
			</p>
		{/if}

		{#if progress.state === 'running'}
			<div class="space-y-2" role="status">
				<div class="flex items-center justify-between gap-2 text-sm text-slate-700">
					<span>{phaseText}</span>
					<span class="tabular-nums">{progress.percent}%</span>
				</div>
				<ProgressBar value={progress.percent} label={phaseText} />
				{#if progress.current}
					<p class="truncate font-mono text-xs text-slate-600" title={progress.current}>
						{m['admin.backup.progress_current']({ name: progress.current })}
					</p>
				{/if}
				{#if progress.entries_total > 0}
					<p class="text-xs tabular-nums text-slate-600">
						{m['admin.backup.progress_counts']({
							done: progress.entries_done,
							total: progress.entries_total,
							bytes: formatBytes(progress.bytes_done, getLocale()),
							bytes_total: formatBytes(progress.bytes_total, getLocale())
						})}
					</p>
				{/if}
			</div>
		{/if}

		{#if status === 'error'}
			<AdminAlert message={failure(loadError)} error={loadError} onretry={() => load()} />
		{:else if status === 'loading'}
			<p use:showLoadingAfterDelay role="status" class="text-slate-600">{m['admin.backup.loading']()}</p>
		{:else if backups.length === 0}
			<p class="text-sm text-slate-600">{m['admin.backup.empty']()}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-600">
						<tr>
							<th scope="col" class="py-2 pr-4">{m['admin.backup.column_created']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.backup.column_size']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.backup.column_backup']()}</th>
							<th scope="col" class="py-2 pr-4 text-right">{m['admin.actions']()}</th>
						</tr>
					</thead>
					<tbody>
						{#each backups as backup (backup.name)}
							<tr class="border-b border-slate-100">
								<td class="whitespace-nowrap py-2 pr-4">{formatTimestamp(backup.created_at)}</td>
								<td class="whitespace-nowrap py-2 pr-4 tabular-nums">
									{formatBytes(backup.size_bytes, getLocale())}
									{#if backup.media}
										<span class="text-slate-500">+ {formatBytes(backup.media.bytes, getLocale())} {m['admin.backup.media_shared']()}</span>
									{/if}
								</td>
								<td class="py-2 pr-4">
									<div class="flex flex-wrap items-center gap-2">
										<span class="font-mono" title={backup.name}>{backupDisplayName(backup.name)}</span>
										{#if backup.encrypted}
											<span class={chip}>{m['admin.backup.encrypted']()}</span>
										{:else}
											<span class={chip}>{m['admin.backup.legacy']()}</span>
										{/if}
										{#if backup.media}<span class={chip}>{m['admin.backup.media']()}</span>{/if}
									</div>
								</td>
								<td class="py-2 pr-4">
									<div class="flex items-center justify-end gap-2">
										<a
											class={iconControlClass}
											href={backupDownloadPath(backup.name)}
											download
											aria-label={`${m['admin.backup.download']()} ${backup.name}`}
											title={`${m['admin.backup.download']()} ${backup.name}`}
										>
											<Icon name="download" class={controlIconClass} />
										</a>
										<button
											type="button"
											class={iconControlClass}
											aria-label={`${m['admin.backup.media']()} ${backup.name}`}
											title={`${m['admin.backup.media']()} ${backup.name}`}
											disabled={blocked || !backup.set || !backup.media}
											onclick={() => (mediaTarget = backup)}
										>
											<Icon name="folder" class={controlIconClass} />
										</button>
										<button
											type="button"
											class={iconControlClass}
											aria-label={`${m['admin.backup.restore']()} ${backup.name}`}
											title={`${m['admin.backup.restore']()} ${backup.name}`}
											disabled={blocked}
											onclick={() => beginRestore(backup.name)}
										>
											<Icon name="rotate-ccw" class={controlIconClass} />
										</button>
										<button
											type="button"
											class={`${iconControlClass} control-danger`}
											aria-label={`${m['admin.backup.delete']()} ${backup.name}`}
											title={`${m['admin.backup.delete']()} ${backup.name}`}
											disabled={blocked}
											onclick={() => remove(backup)}
										>
											<Icon name="trash" class={controlIconClass} />
										</button>
									</div>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<BackupPassphraseDialog
		open={dialog !== null}
		mode={dialog ?? 'create'}
		{busy}
		error={dialogError}
		status={dialog === 'restore' ? restoreStatusText() : ''}
		source={dialog === 'restore' ? restoreLabel : ''}
		requiresPassphrase={dialog === 'restore' ? restoreEncrypted : true}
		onclose={closeDialog}
		onsubmit={dialog === 'create' ? submitCreate : submitRestore}
	/>

	<DialogShell
		open={mediaTarget !== null}
		id="backup-media"
		title={m['admin.backup.media_title']()}
		onclose={() => (mediaTarget = null)}
	>
		{#if mediaTarget}
			<p class="mt-3 break-all font-mono text-sm text-slate-700">{backupDisplayName(mediaTarget.name)}</p>
			<p class="mt-2 text-sm text-slate-600">{m['admin.backup.media_hint']()}</p>
			<ul class="mt-4 max-h-72 divide-y divide-slate-100 overflow-y-auto border-y border-slate-200">
				{#each mediaParts as part (part.number)}
					<li class="flex items-center gap-3 py-2">
						<span class="flex-1 text-sm">{m['admin.backup.media_part']({ part: part.number, total: mediaParts.length })}</span>
						<span class="text-xs tabular-nums text-slate-600">{formatBytes(part.size, getLocale())}</span>
						<a
							class={iconControlClass}
							href={mediaDownloadPath(mediaTarget.set ?? '', part.number)}
							download
							aria-label={`${m['admin.backup.media_part']({ part: part.number, total: mediaParts.length })} ${backupDisplayName(mediaTarget.name)}`}
							title={m['admin.backup.download']()}
						>
							<Icon name="download" class={controlIconClass} />
						</a>
					</li>
				{/each}
			</ul>
			<div class="mt-4 flex justify-end">
				<button type="button" class={primaryButton} onclick={downloadAll}>{m['admin.backup.media_download_all']()}</button>
			</div>
		{/if}
	</DialogShell>
</section>
