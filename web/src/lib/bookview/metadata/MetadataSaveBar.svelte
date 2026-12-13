<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { primaryButton, secondaryButton } from '#lib/admin/ui.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import type { MetadataEditorState } from './editor-state.svelte.js';

	let { editor, showRestore = true }: { editor: MetadataEditorState; showRestore?: boolean } = $props();
</script>

{#if editor.saveError}<AppMessage kind="error" inline message={editor.saveError} />{/if}
{#if editor.recoveryBlocked}
	<button type="button" class={secondaryButton} disabled={editor.saving || editor.recovering}
		onclick={() => editor.recoverFromConflict()}>{m['metadata.save.retry_recovery']()}</button>
{/if}
<div class="save-controls sticky bottom-0 z-10 flex flex-wrap items-center gap-3 border-t border-slate-200 bg-[var(--shell-surface)] py-3">
	<button type="submit" class={primaryButton} aria-label={m['metadata.save.submit']()} disabled={editor.busy || editor.lookupPending || !editor.dirty}>
		{editor.saving ? m['metadata.save.saving']() : m['metadata.save.submit']()}
	</button>
	{#if showRestore}
		<button type="button" class={secondaryButton} disabled={editor.busy || !editor.dirty} onclick={() => editor.restoreAll()}>
			{m['metadata.restore_all']()}
		</button>
	{/if}
</div>
