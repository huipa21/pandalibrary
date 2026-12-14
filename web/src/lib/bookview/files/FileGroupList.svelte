<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import SectionCard from '#lib/ui/SectionCard.svelte';
	import FileRow from './FileRow.svelte';
	import { sortFiles, type FileGroup, type FileItem, type FileSort, type ReaderGroup } from './files-model.js';

	interface Props {
		bookId: number;
		groups: FileGroup[];
		sort: FileSort;
		selectedFileId: number | null;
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

	let { bookId, groups, sort, selectedFileId, online, offlineAvailable, busy, pageCount = null, onChoose, onSave, onRemove, onCopy, canSetDefault, defaultBusy, onToggleDefault, canDelete, onDelete }: Props = $props();

	function groupLabel(group: ReaderGroup): string {
		switch (group) {
			case 'ebook': return m['bv7.group_ebook']();
			case 'document': return m['bv7.group_document']();
			case 'comic': return m['bv7.group_comic']();
			case 'other': return m['bv7.group_other']();
		}
	}
</script>

<SectionCard id="files-list-heading" title={m['bv7.title']()} padding="lg">
	<div class="mt-5 space-y-6">
		{#each groups as group (group.key)}
			<section aria-labelledby={`file-group-${group.key}`}>
				<div class="mb-2 flex items-center justify-between gap-3 text-xs font-semibold uppercase tracking-wider text-slate-500">
					<h3 id={`file-group-${group.key}`}>{groupLabel(group.key)}</h3>
					<span class="font-normal tabular-nums text-slate-400">{group.count}</span>
				</div>
				<ul class="space-y-1">
					{#each sortFiles(group.files, sort) as file (file.id)}
						<FileRow
							{bookId} {file} selected={file.id === selectedFileId} {online} {offlineAvailable} {busy} {pageCount}
							{onChoose} {onSave} {onRemove} {onCopy} {canSetDefault} {defaultBusy} {onToggleDefault} {canDelete} {onDelete}
						/>
					{/each}
				</ul>
			</section>
		{/each}
	</div>
</SectionCard>
