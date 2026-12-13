<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import SectionCard from '#lib/ui/SectionCard.svelte';
	import { formatDate, formatPercent, formatRelative, formatSize } from '../format.js';
	import Icon from '../Icon.svelte';
	import FileIcon from './FileIcon.svelte';
	import ProgressRing from '../ProgressRing.svelte';
	import type { FileItem } from './files-model.js';

	interface Props {
		file: FileItem;
		primary: boolean;
		progressUpdatedAt: string | null;
		online: boolean;
		pageCount?: number | null;
		onCopy: (file: FileItem) => void;
		canSetDefault?: boolean;
		defaultBusy?: boolean;
		onToggleDefault?: (file: FileItem) => void;
	}

	let { file, primary, progressUpdatedAt, online, pageCount = null, onCopy, canSetDefault = false, defaultBusy = false, onToggleDefault }: Props = $props();
</script>

<SectionCard id="file-panel-heading" title={m['bv7.this_file']()} padding="lg" class="lg:self-start">
	{#snippet actions()}
		{#if canSetDefault && onToggleDefault}
			<button
				type="button"
				class="shell-icon-button size-9 disabled:opacity-60 {file.is_default ? 'bg-amber-100 text-amber-800 hover:bg-amber-100' : ''}"
				disabled={!online || defaultBusy}
				aria-busy={defaultBusy}
				aria-pressed={!!file.is_default}
				aria-label={file.is_default ? m['bv8.clear_default']() : m['bv8.set_default']()}
				title={file.is_default ? m['bv8.clear_default_hint']() : m['bv8.set_default_hint']()}
				onclick={() => onToggleDefault(file)}
			><Icon name="star" class="size-5" /></button>
		{/if}
	{/snippet}
	<div class="mt-5 flex min-w-0 items-start gap-4">
		<FileIcon format={file.format} size="lg" />
		<div class="min-w-0">
			<h3 class="line-clamp-3 text-sm font-semibold leading-snug text-slate-900 [overflow-wrap:anywhere]">{file.original_filename}</h3>
			<p class="mt-1 text-xs text-slate-500">{file.format.toUpperCase()} · {formatSize(file.size_bytes)}</p>
			<div class="mt-2 flex flex-wrap gap-1.5">
				{#if primary}<span class="rounded-full bg-emerald-100 px-2 py-0.5 text-xs font-semibold uppercase text-emerald-800">{m['bv7.primary']()}</span>{/if}
				{#if file.saved}<span class="rounded-full bg-sky-100 px-2 py-0.5 text-xs font-semibold uppercase text-sky-800">{m['bv7.offline']()}</span>{/if}
			</div>
		</div>
	</div>
	<div class="mt-5">
		<h3 class="text-xs font-semibold uppercase tracking-wider text-slate-500">{m['bv7.file_name']()}</h3>
		<div class="mt-2 flex min-w-0 items-center gap-2 rounded-lg bg-slate-50 px-3 py-2">
			<code class="min-w-0 flex-1 truncate text-sm text-slate-700" title={file.original_filename}>{file.original_filename}</code>
			<button
				type="button"
				class="shell-icon-button size-8"
				aria-label={m['bv7.copy_name_for']({ name: file.original_filename })}
				onclick={() => onCopy(file)}
			><Icon name="copy" class="size-4" /></button>
		</div>
	</div>
	<dl class="mt-5 space-y-3 text-sm">
		<div class="grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-2"><dt class="text-slate-500">{m['bv7.size']()}</dt><dd class="text-slate-800">{formatSize(file.size_bytes)}</dd></div>
		<div class="grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-2"><dt class="text-slate-500">{m['bv7.added']()}</dt><dd class="text-slate-800">{file.created_at ? formatDate(file.created_at) : m['bv7.unknown_date']()}</dd></div>
	</dl>
	{#if file.blank_page_count && file.blank_page_count > 0}
		<div class="mt-4">
			<AppMessage
				kind="warning"
				inline
				testid="file-blank-pages-warning"
				message={m['bv7.blank_pages_warning']({
					blank: String(file.blank_page_count),
					total: String(pageCount ?? '?')
				})}
			/>
		</div>
	{/if}
	{#if file.progress !== null}
		<div class="mt-5 flex items-center gap-3 rounded-xl bg-emerald-50 p-3">
			<ProgressRing fraction={file.progress} label={m['bv7.read_percent']({ percent: formatPercent(file.progress) })} />
			<div class="min-w-0 text-sm">
				<p class="font-medium text-slate-900">{m['bv7.progress']({ percent: formatPercent(file.progress) })}</p>
				{#if progressUpdatedAt}<p class="mt-1 text-slate-600">{m['bv7.last_read']({ relative: formatRelative(progressUpdatedAt) })}</p>{/if}
			</div>
		</div>
	{/if}
</SectionCard>
