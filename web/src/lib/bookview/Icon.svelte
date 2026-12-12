<script lang="ts" module>
	import { extraIcons, isExtraIcon, type ExtraIconName } from '#lib/entity-icons.js';

	export type IconName =
		| ExtraIconName
		| 'info' | 'play' | 'book-open' | 'notebook' | 'books' | 'library' | 'folder' | 'external' | 'eye' | 'eye-off' | 'folder-plus'
		| 'download' | 'x' | 'chevron-left' | 'chevron-right' | 'chevron-down'
		| 'trash' | 'copy' | 'more' | 'star' | 'star-half' | 'pencil' | 'save' | 'ban'
		| 'search' | 'plus' | 'refresh' | 'file' | 'arrow-left'
		| 'zoom-in' | 'zoom-out' | 'zoom-auto' | 'fit-page' | 'fit-width'
		| 'actual-size' | 'layout-single' | 'layout-continuous' | 'layout-split'
		| 'layout-split-continuous' | 'rotate-ccw' | 'rotate-cw' | 'hand'
		| 'text-cursor' | 'ocr' | 'insert'
		| 'highlighter' | 'underline' | 'strikethrough' | 'bold' | 'italic' | 'message' | 'bookmark-plus'
		| 'type' | 'pen' | 'image' | 'undo' | 'redo' | 'check' | 'move'
		| 'list' | 'list-tree' | 'bookmark' | 'chevrons-left' | 'lock' | 'globe' | 'maximize' | 'minimize' | 'upload'
		| 'home' | 'inbox' | 'chart' | 'clock' | 'users' | 'sliders' | 'settings'
		| 'arrow-down-up' | 'circle-alert' | 'triangle-alert';
</script>

<script lang="ts">
	let { name, class: className = 'size-5' }: { name: IconName; class?: string } = $props();
</script>

{#if isExtraIcon(name)}
	{@const ExtraIcon = extraIcons[name].component}
	<ExtraIcon class={className} strokeWidth={1.75} aria-hidden="true" data-icon={name} />
{:else}
<svg
	aria-hidden="true"
	data-icon={name}
	class={className}
	viewBox={['zoom-in', 'zoom-out', 'zoom-auto', 'fit-page', 'fit-width', 'actual-size', 'layout-single', 'layout-continuous', 'layout-split', 'layout-split-continuous', 'rotate-ccw', 'rotate-cw', 'hand', 'text-cursor', 'insert', 'highlighter', 'underline', 'strikethrough', 'bold', 'italic', 'message', 'bookmark-plus', 'type', 'pen', 'image', 'undo', 'redo', 'check', 'move', 'list'].includes(name) ? '0 0 20 20' : '0 0 24 24'}
	fill="none"
	stroke="currentColor"
	stroke-width="1.75"
	stroke-linecap="round"
	stroke-linejoin="round"
>
	{#if name === 'info'}
		<circle cx="12" cy="12" r="9" /><path d="M12 11v5m0-8h.01" />
	{:else if name === 'circle-alert'}
		<circle cx="12" cy="12" r="9" /><path d="M12 7v6m0 3h.01" />
	{:else if name === 'triangle-alert'}
		<path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z" /><path d="M12 9v4m0 3h.01" />
	{:else if name === 'play'}
		<path d="m8 5 11 7-11 7z" />
	{:else if name === 'book-open'}
		<path d="M12 6.5c-2-2-5-2.5-9-1.5v13c4-1 7-.5 9 1.5m0-13c2-2 5-2.5 9-1.5v13c-4-1-7-.5-9 1.5m0-13v13" />
	{:else if name === 'notebook'}
		<rect x="5" y="3" width="15" height="18" rx="2" /><path d="M8 3v18M3 7h4M3 12h4M3 17h4M12 8h4M12 12h4" />
	{:else if name === 'books'}
		<path d="M3 4h4v16H3zM7 4h4v16H7zM14 4l4-1 4 16-4 1-4-16ZM3 8h8M3 16h8" />
	{:else if name === 'library'}
		<path d="M3 21h18M4 10h16M3 7l9-4 9 4v3H3V7Zm3 3v11m6-11v11m6-11v11" />
	{:else if name === 'folder'}
		<path d="M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
	{:else if name === 'external'}
		<path d="M13 5h6v6m0-6-9 9M19 14v4a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h4" />
	{:else if name === 'eye' || name === 'eye-off'}
		<path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6Z" /><circle cx="12" cy="12" r="2.5" />
		{#if name === 'eye-off'}<path d="M4 4l16 16" />{/if}
	{:else if name === 'lock'}
		<rect x="5" y="10" width="14" height="11" rx="2" /><path d="M8 10V7a4 4 0 0 1 8 0v3M12 14v3" />
	{:else if name === 'globe'}
		<circle cx="12" cy="12" r="9" /><ellipse cx="12" cy="12" rx="4" ry="9" /><path d="M3 12h18" />
	{:else if name === 'folder-plus'}
		<path d="M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM12 10v6m-3-3h6" />
	{:else if name === 'download'}
		<path d="M12 3v12m-4-4 4 4 4-4M4 17v2a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-2" />
	{:else if name === 'upload'}
		<path d="M12 15V3m-4 4 4-4 4 4M4 17v2a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-2" />
	{:else if name === 'x'}
		<path d="M6 6l12 12M18 6 6 18" />
	{:else if name === 'chevron-left'}
		<path d="m15 6-6 6 6 6" />
	{:else if name === 'chevron-right'}
		<path d="m9 6 6 6-6 6" />
	{:else if name === 'chevron-down'}
		<path d="m6 9 6 6 6-6" />
	{:else if name === 'ban'}
		<circle cx="12" cy="12" r="9" /><path d="m5.6 5.6 12.8 12.8" />
	{:else if name === 'trash'}
		<path d="M4 7h16M9 7V4h6v3m3 0-1 13H7L6 7m4 4v5m4-5v5" />
	{:else if name === 'copy'}
		<rect x="8" y="8" width="11" height="12" rx="2" /><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h2" />
	{:else if name === 'more'}
		<circle cx="5" cy="12" r="1" /><circle cx="12" cy="12" r="1" /><circle cx="19" cy="12" r="1" />
	{:else if name === 'star' || name === 'star-half'}
		<path d="m12 3 2.8 5.7 6.3.9-4.5 4.4 1.1 6.2-5.7-3-5.7 3 1.1-6.2-4.5-4.4 6.3-.9z" />
		{#if name === 'star-half'}
			<path d="M12 3v14.2l-5.7 3 1.1-6.2L2.9 9.6l6.3-.9z" fill="currentColor" stroke="none" />
		{/if}
	{:else if name === 'pencil'}
		<path d="m4 20 4.2-.8L19 8.4 15.6 5 4.8 15.8zM14 6.6 17.4 10M4 20l.8-4.2" />
	{:else if name === 'save'}
		<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h12l4 4v12a2 2 0 0 1-2 2Z" />
		<path d="M7 3v6h10V3M7 21v-8h10v8" />
	{:else if name === 'search'}
		<circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 4 4" />
	{:else if name === 'plus'}
		<path d="M12 5v14M5 12h14" />
	{:else if name === 'refresh'}
		<path d="M20 7v5h-5M4 17v-5h5M5 9a7 7 0 0 1 12-2l3 5M19 15a7 7 0 0 1-12 2l-3-5" />
	{:else if name === 'file'}
		<path d="M6 3h8l4 4v14H6zM14 3v5h4" />
	{:else if name === 'arrow-left'}
		<path d="M19 12H5m6-6-6 6 6 6" />
	{:else if name === 'zoom-in' || name === 'zoom-out'}
		<circle cx="8" cy="8" r="5" /><path d="m12 12 5 5M5.5 8h5" />
		{#if name === 'zoom-in'}<path d="M8 5.5v5" />{/if}
	{:else if name === 'zoom-auto'}
		<circle cx="8" cy="8" r="5" /><path d="m12 12 5 5M5.5 10 8 5l2.5 5M6.5 8.5h3" />
	{:else if name === 'fit-page'}
		<path d="M6 2h8v16H6zM2 6V2h2m12 0h2v4M2 14v4h2m12 0h2v-4" />
	{:else if name === 'fit-width'}
		<path d="M6 2h8v4M6 14v4h8v-4M2 10h16M5 7l-3 3 3 3m10-6 3 3-3 3" />
	{:else if name === 'actual-size'}
		<path d="M3 2h14v16H3zM6 8l2-1v6m4-5 2-1v6" />
	{:else if name === 'layout-single'}
		<rect x="4" y="2" width="12" height="16" rx="1" />
	{:else if name === 'layout-continuous'}
		<path d="M4 1h12v4H4zM4 8h12v11H4z" />
	{:else if name === 'layout-split'}
		<rect x="2" y="3" width="16" height="14" rx="1" /><path d="M10 3v14" />
	{:else if name === 'layout-split-continuous'}
		<path d="M2 1h16v4H2zM2 8h16v11H2zM10 1v4m0 3v11" />
	{:else if name === 'rotate-ccw'}
		<path d="M3 3v5h5M3 8a7 7 0 1 1 0 5" />
	{:else if name === 'rotate-cw'}
		<path d="M17 3v5h-5m5 0a7 7 0 1 0 0 5" />
	{:else if name === 'hand'}
		<path d="M6 10V5a1.5 1.5 0 0 1 3 0v5-7a1.5 1.5 0 0 1 3 0v7-5a1.5 1.5 0 0 1 3 0v5-2a1.5 1.5 0 0 1 3 0v5c0 4-2 6-6 6H9c-2 0-3-1-4-3l-3-5c-1-2 1-3 2-2l2 2" />
	{:else if name === 'text-cursor'}
		<path d="M6 2h2l2 2 2-2h2M10 4v12m-4 2h2l2-2 2 2h2" />
	{:else if name === 'ocr'}
		<path d="M3 7V5a2 2 0 0 1 2-2h2M17 3h2a2 2 0 0 1 2 2v2M21 17v2a2 2 0 0 1-2 2h-2M7 21H5a2 2 0 0 1-2-2v-2M7 8h10M7 12h10M7 16h6" />
	{:else if name === 'insert'}
		<circle cx="10" cy="10" r="8" /><path d="M10 6v8M6 10h8" />
	{:else if name === 'highlighter'}
		<path d="m6 11 8-8 3 3-8 8-3-3Zm0 0-2 4 2 2 3-3M2 18h8" />
	{:else if name === 'underline'}
		<path d="M5 3v7a5 5 0 0 0 10 0V3M3 18h14" />
	{:else if name === 'strikethrough'}
		<path d="M15 5c-1-3-10-3-10 1 0 2 2 3 5 4s5 2 5 4c0 4-9 4-10 1M2 10h16" />
	{:else if name === 'bold'}
		<path d="M6 3h5.5a3.5 3.5 0 0 1 0 7H6V3Zm0 7h6a3.5 3.5 0 0 1 0 7H6v-7Z" />
	{:else if name === 'italic'}
		<path d="M9 3h7M4 17h7M12 3 8 17" />
	{:else if name === 'message'}
		<path d="M3 3h14v11H8l-5 3V3Zm3 4h8m-8 3h5" />
	{:else if name === 'bookmark-plus'}
		<path d="M4 2h12v16l-6-4-6 4V2Zm6 3v6M7 8h6" />
	{:else if name === 'type'}
		<path d="M3 5V3h14v2M10 3v14m-3 0h6" />
	{:else if name === 'pen'}
		<path d="m4 13 9-10 4 4-10 9-4 1 1-4Zm7-8 4 4M2 19h16" />
	{:else if name === 'image'}
		<rect x="2" y="3" width="16" height="14" rx="1" /><circle cx="7" cy="7" r="1" /><path d="m2 14 5-4 4 3 3-3 4 4" />
	{:else if name === 'undo'}
		<path d="M7 3 2 8l5 5M2 8h10a5 5 0 0 1 0 10h-2" />
	{:else if name === 'redo'}
		<path d="M13 3 18 8l-5 5M18 8H8a5 5 0 0 0 0 10h2" />
	{:else if name === 'check'}
		<path d="m3 10 5 5L17 5" />
	{:else if name === 'move'}
		<path d="M10 2v16M2 10h16M7 5l3-3 3 3m-6 10 3 3 3-3M5 7l-3 3 3 3m10-6 3 3-3 3" />
	{:else if name === 'list'}
		<circle cx="4" cy="5" r="1.25" fill="currentColor" /><circle cx="4" cy="10" r="1.25" fill="currentColor" /><circle cx="4" cy="15" r="1.25" fill="currentColor" /><path d="M8 5h9M8 10h9M8 15h9" />
	{:else if name === 'list-tree'}
		<path d="M3 5h4m-2 0v12a2 2 0 0 0 2 2h1M5 12h3M11 5h10M11 12h10M11 19h10" />
	{:else if name === 'bookmark'}
		<path d="M6 3h12v18l-6-4-6 4z" />
	{:else if name === 'chevrons-left'}
		<path d="m11 17-5-5 5-5m7 10-5-5 5-5" />
	{:else if name === 'maximize'}
		<path d="M15 3h6v6m0-6-7 7M9 21H3v-6m0 6 7-7" />
	{:else if name === 'minimize'}
		<path d="M3 3l6 6m0-6v6H3M21 21l-6-6m0 6v-6h6" />
	{:else if name === 'home'}
		<path d="m3 10 9-7 9 7M5 9v12h5v-7h4v7h5V9" />
	{:else if name === 'inbox'}
		<path d="M3 13 6 4h12l3 9v7H3zM3 13h5l2 3h4l2-3h5" />
	{:else if name === 'chart'}
		<path d="M4 3v17h17M8 16v-5m5 5V6m5 10V9" />
	{:else if name === 'clock'}
		<circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" />
	{:else if name === 'users'}
		<circle cx="9" cy="8" r="3" /><path d="M3 21v-2a6 6 0 0 1 12 0v2M16 5a3 3 0 0 1 0 6m5 10v-2a6 6 0 0 0-4-5.7" />
	{:else if name === 'sliders'}
		<path d="M4 6h16M4 18h16M4 12h16" /><circle cx="8" cy="6" r="2" fill="white" /><circle cx="16" cy="12" r="2" fill="white" /><circle cx="10" cy="18" r="2" fill="white" />
	{:else if name === 'arrow-down-up'}
		<path d="M7 4v14m0 0-3.5-3.5M7 18l3.5-3.5M17 20V6m0 0-3.5 3.5M17 6l3.5 3.5" />
	{:else if name === 'settings'}
		<circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06A1.7 1.7 0 0 0 15 19.4a1.7 1.7 0 0 0-1 .6 1.7 1.7 0 0 0-.4 1.1V21a2 2 0 1 1-4 0v-.09A1.7 1.7 0 0 0 8.6 19.4a1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.7 1.7 0 0 0 4.6 15a1.7 1.7 0 0 0-.6-1 1.7 1.7 0 0 0-1.1-.4H3a2 2 0 1 1 0-4h.09A1.7 1.7 0 0 0 4.6 8.6a1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.7 1.7 0 0 0 9 4.6a1.7 1.7 0 0 0 1-.6 1.7 1.7 0 0 0 .4-1.1V3a2 2 0 1 1 4 0v.09A1.7 1.7 0 0 0 15.4 4.6a1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.7 1.7 0 0 0 19.4 9c.1.37.32.7.6 1 .3.27.68.42 1.1.4H21a2 2 0 1 1 0 4h-.09a1.7 1.7 0 0 0-1.51.6z" />
	{/if}
</svg>
{/if}
