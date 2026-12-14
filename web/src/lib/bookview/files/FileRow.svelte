<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { formatDate, formatPercent, formatSize } from '../format.js';
	import Icon from '../Icon.svelte';
	import FileIcon from './FileIcon.svelte';
	import FileMenu from './FileMenu.svelte';
	import { truncateFileName, type FileItem } from './files-model.js';

	interface Props {
		bookId: number;
		file: FileItem;
		selected: boolean;
		online: boolean;
		offlineAvailable: boolean;
		busy: boolean;
		pageCount?: number | null;
		onChoose: (id: number) => void;
		onSave: (file: FileItem) => void;
		onRemove: (file: FileItem) => void;
		onCopy: (file: FileItem) => void;
		canSetDefault: boolean;
		defaultBusy: boolean;
		onToggleDefault: (file: FileItem) => void;
		canDelete: boolean;
		onDelete: (file: FileItem) => void;
	}

	let { bookId, file, selected, online, offlineAvailable, busy, pageCount = null, onChoose, onSave, onRemove, onCopy, canSetDefault, defaultBusy, onToggleDefault, canDelete, onDelete }: Props = $props();
</script>

<li class={`flex min-w-0 flex-wrap items-center gap-2 rounded-xl p-2 sm:p-3 ${selected ? 'bg-slate-100' : 'hover:bg-slate-50'}`}>
	<button
		type="button"
		class="flex min-w-[10rem] flex-1 items-center gap-3 rounded-lg text-left focus-visible:outline-2 focus-visible:outline-emerald-700"
		aria-label={m['bv7.select_file']({ name: file.original_filename })}
		aria-pressed={selected}
		onclick={() => onChoose(file.id)}
	>
		<FileIcon format={file.format} />
		<span class="min-w-0">
			<span class="block truncate font-medium text-slate-900" title={file.original_filename}>{truncateFileName(file.original_filename, 48)}</span>
			<span class="mt-1 flex flex-wrap items-center gap-2 text-xs text-slate-500">
				{#if file.progress !== null}
					<span class="rounded-full bg-emerald-100 px-2 py-0.5 font-semibold uppercase text-emerald-800">{m['bv7.read_percent']({ percent: formatPercent(file.progress) })}</span>
					<span aria-hidden="true">·</span>
				{/if}
				<span>{formatSize(file.size_bytes)}</span>
				<span aria-hidden="true">·</span>
				{#if file.created_at}
					<span>{m['bv7.added']()} <time datetime={file.created_at}>{file.created_at ? formatDate(file.created_at) : m['bv7.unknown_date']()}</time></span>
				{:else}
					<span>{m['bv7.added']()} {m['bv7.unknown_date']()}</span>
				{/if}
				{#if file.saved}
					<span class="rounded-full bg-sky-100 px-2 py-0.5 font-semibold uppercase text-sky-800">{m['bv7.offline']()}</span>
				{/if}
				{#if file.is_default}
					<span role="img" aria-label={m['bv8.default']()} title={m['bv8.default']()}><Icon name="star" class="size-4 text-amber-600" /></span>
				{/if}
				{#if (file.blank_page_count ?? 0) > 0}
					<span role="img" aria-label={m['bv7.blank_pages_warning']({ blank: String(file.blank_page_count), total: String(pageCount ?? '?') })} title={m['bv7.blank_pages_warning']({ blank: String(file.blank_page_count), total: String(pageCount ?? '?') })}><Icon name="triangle-alert" class="size-4 text-amber-600" /></span>
				{/if}
			</span>
		</span>
	</button>
	<div class="ml-auto flex shrink-0 items-center gap-1">
		<FileMenu {file} {online} {offlineAvailable} {busy} {onSave} {onRemove} {onCopy} {canSetDefault} {defaultBusy} {onToggleDefault} {canDelete} {onDelete} />
	</div>
</li>
