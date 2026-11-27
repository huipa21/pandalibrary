<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import ToolbarMenu from './ToolbarMenu.svelte';
	import MenuItem from './MenuItem.svelte';
	import type { PdfLayout } from './types.js';
	let { layout, disabled = false, autoOcr = false, onlayout, onauto }: {
		layout: PdfLayout; disabled?: boolean; autoOcr?: boolean;
		onlayout: (layout: PdfLayout) => void; onauto?: (enabled: boolean) => void;
	} = $props();
</script>

<ToolbarMenu label={m['pv4.display']()} icon="layout-single" {disabled}>
	<MenuItem label={m['pv4.single']()} icon="layout-single" role="menuitemradio" checked={layout === 'single'} onchoose={() => onlayout('single')} />
	<MenuItem label={m['pv4.single_continuous']()} icon="layout-continuous" role="menuitemradio" checked={layout === 'single-continuous'} onchoose={() => onlayout('single-continuous')} />
	<MenuItem label={m['pv4.split']()} icon="layout-split" role="menuitemradio" checked={layout === 'split'} onchoose={() => onlayout('split')} />
	<MenuItem label={m['pv4.split_continuous']()} icon="layout-split-continuous" role="menuitemradio" checked={layout === 'split-continuous'} onchoose={() => onlayout('split-continuous')} />
	{#if onauto}
		<div class="pv4-separator" role="separator"></div>
		<MenuItem label={m['pv4.ocr']()} icon="ocr" role="menuitemcheckbox" checked={autoOcr} onchoose={() => onauto?.(!autoOcr)} />
	{/if}
</ToolbarMenu>
