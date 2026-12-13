<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { ApiError } from '#lib/api/client.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import BackupPassphraseDialog from '#lib/admin/BackupPassphraseDialog.svelte';
	import { backupDownloadPath, createBackup, deleteBackup, listBackups, restoreBackup, type Backup } from '#lib/admin/backup.js';
	import { adminErrorKey } from '#lib/admin/form.js';
	import { formatTimestamp } from '#lib/admin/jobs.js';
	import { panelClass, warningBox } from '#lib/admin/ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, helpControlClass, iconControlClass, primaryIconControlClass } from '#lib/catalog/filter-styles.js';
	import { translate } from '#lib/paging/translate.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import HelpPopover from '#lib/ui/HelpPopover.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';

	let backups = $state<Backup[]>([]);
	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let loadError = $state<unknown>(null);
	let error = $state('');
	let busy = $state(false);
	let pending = $state(false);
	let dialog = $state<'create' | 'restore' | null>(null);
	let restoreSource = $state<string | File | null>(null);
	let dialogError = $state('');
	let fileInput = $state<HTMLInputElement | null>(null);
	const blocked = $derived(busy || pending || status !== 'ready');
	const restoreEncrypted = $derived(
		typeof restoreSource === 'string'
			? backups.find((backup) => backup.name === restoreSource)?.encrypted ?? true
			: restoreSource?.name.endsWith('.age') ?? true
	);
	const restoreSourceName = $derived(
		typeof restoreSource === 'string' ? restoreSource : restoreSource?.name ?? ''
	);

	onMount(() => {
		const controller = new AbortController();
		void load(controller.signal);
		return () => controller.abort();
	});

	async function load(signal?: AbortSignal) {
		status = 'loading';
		loadError = null;
		try {
			const result = await listBackups(signal);
			backups = result.backups;
			pending = result.restore_pending;
			status = 'ready';
		} catch (cause) {
			if (signal?.aborted) return;
			loadError = cause;
			status = 'error';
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
			const backup = await createBackup(passphrase);
			dialog = null;
			pushToast({ kind: 'success', message: m['admin.backup.created']({ name: backup.name }) });
			await load();
		} catch (cause) {
			dialogError = failure(cause);
		} finally {
			busy = false;
		}
	}

	async function beginRestore(source: string | File) {
		if (blocked) return;
		const name = typeof source === 'string' ? source : source.name;
		if (!(await confirmAction(m['admin.backup.restore_confirm']({ name })))) return;
		if (blocked) return;
		restoreSource = source;
		dialogError = '';
		dialog = 'restore';
	}

	function pickFile(event: Event & { currentTarget: HTMLInputElement }) {
		const input = event.currentTarget;
		const picked = input.files?.[0] ?? null;
		input.value = '';
		error = '';
		if (!picked) return;
		if (picked.size === 0 || !(picked.name.endsWith('.tar.gz') || picked.name.endsWith('.age'))) {
			error = m['admin.backup.file_required']();
			return;
		}
		void beginRestore(picked);
	}

	async function remove(backup: Backup) {
		if (blocked) return;
		if (!(await confirmAction(m['admin.backup.delete_confirm']({ name: backup.name })))) return;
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
		const source = restoreSource;
		if (!source || busy) return;
		busy = true;
		dialogError = '';
		error = '';
		try {
			await restoreBackup(source, passphrase);
			pending = true;
			dialog = null;
			restoreSource = null;
		} catch (cause) {
			dialogError = failure(cause);
		} finally {
			busy = false;
		}
	}

	function closeDialog() {
		if (busy) return;
		dialog = null;
		restoreSource = null;
		dialogError = '';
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
					accept=".tar.gz,.age"
					tabindex="-1"
					aria-hidden="true"
					disabled={blocked}
					onchange={pickFile}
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
		{#if pending}<p class={warningBox} role="status">{m['admin.backup.staged']()}</p>{/if}
		{#if busy}<p class="text-slate-600" role="status">{m['admin.backup.working']()}</p>{/if}

		{#if status === 'error'}
			<AdminAlert message={failure(loadError)} error={loadError} onretry={() => load()} />
		{:else if status === 'loading'}
			<p use:showLoadingAfterDelay role="status" class="text-slate-600">{m['admin.backup.loading']()}</p>
		{:else if backups.length === 0}
			<p class="text-sm text-slate-600">{m['admin.backup.empty']()}</p>
		{:else}
			<ul class="divide-y divide-slate-200 border-t border-slate-200">
				{#each backups as backup (backup.name)}
					<li class="flex flex-wrap items-center gap-3 py-3">
						<div class="min-w-0 flex-1 space-y-1">
							<p class="break-all font-mono text-sm">{backup.name}</p>
							<p class="text-xs text-slate-600">
								{formatTimestamp(backup.created_at)} · {(backup.size_bytes / 1024 / 1024).toFixed(2)} MiB ·
								{backup.encrypted ? m['admin.backup.encrypted']() : m['admin.backup.legacy']()}
							</p>
						</div>
						<div class="flex items-center gap-2">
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
					</li>
				{/each}
			</ul>
		{/if}
	</section>

	<BackupPassphraseDialog
		open={dialog !== null}
		mode={dialog ?? 'create'}
		{busy}
		error={dialogError}
		source={dialog === 'restore' ? restoreSourceName : ''}
		requiresPassphrase={dialog === 'restore' ? restoreEncrypted : true}
		onclose={closeDialog}
		onsubmit={dialog === 'create' ? submitCreate : submitRestore}
	/>
</section>
