<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { formatBytes } from '#lib/bookheap/upload-queue.svelte.js';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { inputClass, panelClass, primaryButton, secondaryButton } from '#lib/admin/ui.js';
	import { fetchStorageReport, saveStorageSettings } from '#lib/admin/api.js';
	import { GB, type StorageLimits, type StorageReport } from '#lib/admin/storage.js';

	type Status = 'loading' | 'ready' | 'error';

	let status = $state<Status>('loading');
	let report = $state<StorageReport | null>(null);
	let loadedSettings = $state<StorageLimits>({ version: 1, max_books: 0, max_files: 0, max_bytes: 0 });
	let draft = $state<StorageLimits>({ version: 1, max_books: 0, max_files: 0, max_bytes: 0 });
	let saving = $state(false);
	let saveError = $state('');
	let loadError = $state('');

	// The byte quota is edited in GB; keep the typed text so a trailing "." or an empty
	// field survives editing instead of being reformatted on every keystroke.
	let booksInput = $state('0');
	let filesInput = $state('0');
	let gbInput = $state('0.0');

	let controller: AbortController | null = null;

	const dirty = $derived(JSON.stringify(draft) !== JSON.stringify(loadedSettings));
	const valid = $derived(
		Number.isInteger(draft.max_books) && draft.max_books >= 0 &&
		Number.isInteger(draft.max_files) && draft.max_files >= 0 &&
		Number.isFinite(draft.max_bytes) && draft.max_bytes >= 0
	);

	onMount(() => {
		void load();
		return () => controller?.abort();
	});

	async function load() {
		controller?.abort();
		controller = new AbortController();
		const signal = controller.signal;
		status = 'loading';
		loadError = '';
		saveError = '';
		try {
			const fresh = await fetchStorageReport(signal);
			if (signal.aborted) return;
			report = fresh.report;
			applySettings(fresh.settings);
			status = 'ready';
		} catch (cause) {
			if (signal.aborted) return;
			console.error('Could not load storage usage', cause);
			loadError = m['admin.storage.load_error']();
			status = 'error';
		}
	}

	function applySettings(settings: StorageLimits) {
		const next = { ...settings };
		loadedSettings = { ...next };
		draft = { ...next };
		booksInput = String(next.max_books);
		filesInput = String(next.max_files);
		gbInput = (next.max_bytes / GB).toFixed(1);
	}

	function parseCount(raw: string): number {
		if (raw.trim() === '') return Number.NaN;
		return Number(raw);
	}

	function parseBytes(raw: string): number {
		if (raw.trim() === '') return Number.NaN;
		const gb = Number(raw);
		return Number.isFinite(gb) ? Math.round(gb * GB) : Number.NaN;
	}

	function markDirty() {
		saveError = '';
	}

	function updateBooks(event: Event) {
		booksInput = (event.currentTarget as HTMLInputElement).value;
		draft.max_books = parseCount(booksInput);
		markDirty();
	}

	function updateFiles(event: Event) {
		filesInput = (event.currentTarget as HTMLInputElement).value;
		draft.max_files = parseCount(filesInput);
		markDirty();
	}

	function updateBytes(event: Event) {
		gbInput = (event.currentTarget as HTMLInputElement).value;
		draft.max_bytes = parseBytes(gbInput);
		markDirty();
	}

	function discard() {
		applySettings(loadedSettings);
		saveError = '';
	}

	async function save() {
		saveError = '';
		if (!valid) {
			saveError = m['admin.storage.save_error']();
			return;
		}
		saving = true;
		try {
			const saved = await saveStorageSettings({ ...draft });
			applySettings(saved);
			pushToast({ kind: 'success', message: m['admin.storage.saved']() });
		} catch (cause) {
			console.error('Could not save storage limits', cause);
			saveError = m['admin.storage.save_error']();
		} finally {
			saving = false;
		}
	}

	function formatSize(bytes: number): string {
		return formatBytes(bytes, getLocale());
	}
</script>

<svelte:head>
	<title>{m['admin.tabs.storage']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-6" aria-labelledby="storage-heading">
	<h1 id="storage-heading" class="sr-only">{m['admin.tabs.storage']()}</h1>

	{#if status === 'loading'}
		<section class={panelClass} aria-busy="true">
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.loading']()}</p>
		</section>
	{:else if status === 'error'}
		<section class={panelClass}>
			<AppMessage kind="error" inline message={loadError} action={{ label: m['admin.retry'](), onclick: load }} />
		</section>
	{:else if report}
		<section class={panelClass} aria-labelledby="storage-summary-heading">
			<div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 pb-4">
				<h2 id="storage-summary-heading" class="text-xl font-semibold">{m['admin.storage.summary']()}</h2>
				<button type="button" class={secondaryButton} disabled={saving} onclick={load}>
					{m['admin.storage.refresh']()}
				</button>
			</div>

			<dl class="grid gap-4 sm:grid-cols-3 lg:grid-cols-6">
				<div class="rounded-lg bg-slate-50 p-3">
					<dt class="text-xs font-medium text-slate-500">{m['admin.storage.libraries']()}</dt>
					<dd class="text-lg font-semibold tabular-nums">{report.totals.libraries}</dd>
				</div>
				<div class="rounded-lg bg-slate-50 p-3">
					<dt class="text-xs font-medium text-slate-500">{m['admin.storage.books']()}</dt>
					<dd class="text-lg font-semibold tabular-nums">{report.totals.books}</dd>
				</div>
				<div class="rounded-lg bg-slate-50 p-3">
					<dt class="text-xs font-medium text-slate-500">{m['admin.storage.files']()}</dt>
					<dd class="text-lg font-semibold tabular-nums">{report.totals.files}</dd>
				</div>
				<div class="rounded-lg bg-slate-50 p-3">
					<dt class="text-xs font-medium text-slate-500">{m['admin.storage.logical']()}</dt>
					<dd class="text-lg font-semibold tabular-nums">{formatSize(report.totals.bytes)}</dd>
				</div>
				<div class="rounded-lg bg-slate-50 p-3">
					<dt class="text-xs font-medium text-slate-500">{m['admin.storage.physical']()}</dt>
					<dd class="text-lg font-semibold tabular-nums">{formatSize(report.totals.physical_bytes)}</dd>
				</div>
				<div class="rounded-lg bg-slate-50 p-3">
					<dt class="text-xs font-medium text-slate-500">{m['admin.storage.staging']()}</dt>
					<dd class="text-lg font-semibold tabular-nums">{formatSize(report.totals.staging_bytes)}</dd>
					<dd class="text-xs text-slate-500 tabular-nums">{report.totals.staging_files}</dd>
				</div>
			</dl>

			<dl class="grid gap-4 border-t border-slate-200 pt-4 sm:grid-cols-2">
				<div>
					<dt class="text-sm font-medium text-slate-700">{m['admin.storage.trash']()}</dt>
					<dd class="text-sm text-slate-600 tabular-nums">
						{report.totals.trashed_books} · {report.totals.trashed_files} · {formatSize(report.totals.trashed_bytes)}
					</dd>
				</div>
				<div>
					<dt class="text-sm font-medium text-slate-700">{m['admin.storage.disk']()}</dt>
					<dd class="text-sm text-slate-600 tabular-nums">
						{report.disk ? `${report.disk.files} · ${formatSize(report.disk.bytes)}` : '—'}
					</dd>
				</div>
			</dl>

			<p class="text-xs text-slate-500">{m['admin.storage.logical_physical_hint']()}</p>
			<p class="text-xs text-slate-500">{m['admin.storage.trash_hint']()}</p>
		</section>

		<section class={panelClass} aria-labelledby="storage-quota-heading">
			<div class="space-y-1">
				<h2 id="storage-quota-heading" class="text-xl font-semibold">{m['admin.storage.quota']()}</h2>
				<p class="max-w-3xl text-sm text-slate-600">{m['admin.storage.quota_hint']()}</p>
			</div>

			<div class="grid gap-4 sm:grid-cols-3">
				<label class="block space-y-2 text-sm font-medium" for="storage-max-books">
					<span>{m['admin.storage.max_books']()}</span>
					<input id="storage-max-books" class={`w-full ${inputClass}`} type="number" min="0" step="1"
						value={booksInput} oninput={updateBooks} />
				</label>
				<label class="block space-y-2 text-sm font-medium" for="storage-max-files">
					<span>{m['admin.storage.max_files']()}</span>
					<input id="storage-max-files" class={`w-full ${inputClass}`} type="number" min="0" step="1"
						value={filesInput} oninput={updateFiles} />
				</label>
				<label class="block space-y-2 text-sm font-medium" for="storage-max-bytes">
					<span>{m['admin.storage.max_bytes']()}</span>
					<input id="storage-max-bytes" class={`w-full ${inputClass}`} type="number" min="0" step="0.1"
						value={gbInput} oninput={updateBytes} />
				</label>
			</div>

			{#if saveError}<AppMessage kind="error" inline message={saveError} />{/if}

			<div class="flex flex-wrap items-center gap-3">
				<button type="button" class={primaryButton} disabled={saving || !dirty || !valid} onclick={save}>
					{saving ? m['admin.storage.saving']() : m['admin.storage.save']()}
				</button>
				{#if dirty}
					<button type="button" class={secondaryButton} disabled={saving} onclick={discard}>{m['admin.storage.discard']()}</button>
					<span class="text-sm text-amber-800" role="status">{m['admin.storage.unsaved']()}</span>
				{/if}
			</div>
		</section>

		<section class={panelClass} aria-labelledby="storage-libraries-heading">
			<h2 id="storage-libraries-heading" class="text-xl font-semibold">{m['admin.storage.table']()}</h2>

			{#if report.libraries.length === 0}
				<p class="text-slate-600">{m['admin.storage.empty']()}</p>
			{:else}
				<div class="overflow-x-auto">
					<table class="w-full text-left text-sm">
						<thead class="border-b border-slate-200 text-slate-600"><tr>
							<th scope="col" class="py-2 pr-4">{m['admin.storage.library']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.storage.books']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.storage.files']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.storage.size']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.storage.trash']()}</th>
							<th scope="col" class="py-2">{m['admin.storage.types']()}</th>
						</tr></thead>
						<tbody>
							{#each report.libraries as library (library.id)}
								<tr class="border-b border-slate-100 align-top">
									<td class="py-2 pr-4">
										{#if library.kind === 'public'}
											{library.name}
										{:else}
											{m['admin.storage.private_shelf']({ username: library.owner_username ?? `#${library.id}` })}
										{/if}
									</td>
									<td class="py-2 pr-4 tabular-nums">{library.books}</td>
									<td class="py-2 pr-4 tabular-nums">{library.files}</td>
									<td class="py-2 pr-4 tabular-nums">{formatSize(library.bytes)}</td>
									<td class="py-2 pr-4 tabular-nums">
										{#if library.trashed_books === 0 && library.trashed_files === 0}
											—
										{:else}
											{library.trashed_books} · {formatSize(library.trashed_bytes)}
										{/if}
									</td>
									<td class="py-2">
										{#if library.formats.length === 0}
											—
										{:else}
											<ul class="space-y-0.5">
												{#each library.formats as format (format.format)}
													<li>{format.format} · {format.files} files · {formatSize(format.bytes)}</li>
												{/each}
											</ul>
										{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>

		<section class={panelClass} aria-labelledby="storage-heap-heading">
			<h2 id="storage-heap-heading" class="text-xl font-semibold">{m['admin.storage.heap']()}</h2>

			<div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-2">
				<span class="text-sm font-medium text-slate-700">{m['admin.storage.public_heap']()}</span>
				<span class="text-sm text-slate-600 tabular-nums">{report.public_heap.items} · {formatSize(report.public_heap.bytes)}</span>
			</div>

			<div class="space-y-2">
				<h3 class="text-sm font-medium text-slate-700">{m['admin.storage.private_heap']()}</h3>
				{#if report.private_heap.length === 0}
					<p class="text-sm text-slate-600">—</p>
				{:else}
					<div class="overflow-x-auto">
						<table class="w-full text-left text-sm">
							<thead class="border-b border-slate-200 text-slate-600"><tr>
								<th scope="col" class="py-2 pr-4">{m['admin.storage.user']()}</th>
								<th scope="col" class="py-2 pr-4">{m['admin.storage.items']()}</th>
								<th scope="col" class="py-2">{m['admin.storage.size']()}</th>
							</tr></thead>
							<tbody>
								{#each report.private_heap as heap (heap.user_id)}
									<tr class="border-b border-slate-100">
										<td class="py-2 pr-4">{heap.username}</td>
										<td class="py-2 pr-4 tabular-nums">{heap.items}</td>
										<td class="py-2 tabular-nums">{formatSize(heap.bytes)}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
			</div>
		</section>
	{/if}
</section>
