<script lang="ts">
	import type { CannedResponse } from '#lib/types.js';
	import { cn } from '#lib/utils.js';

	let {
		replies,
		query,
		onpick,
		onclose
	}: { replies: CannedResponse[]; query: string; onpick: (r: CannedResponse) => void; onclose: () => void } = $props();

	let active = $state(0);

	const matches = $derived.by(() => {
		const q = query.toLowerCase();
		const starts = replies.filter((r) => r.shortcut.startsWith(q));
		const rest = replies.filter((r) => !r.shortcut.startsWith(q) && `${r.shortcut} ${r.title} ${r.body}`.toLowerCase().includes(q));
		return [...starts, ...rest].slice(0, 8);
	});

	$effect(() => {
		query;
		active = 0;
	});

	/** key handles a keydown from the textarea; true means it was used. */
	export function key(e: KeyboardEvent): boolean {
		if (e.key === 'Escape') {
			onclose();
			return true;
		}
		if (!matches.length) return false;
		if (e.key === 'ArrowDown') active = (active + 1) % matches.length;
		else if (e.key === 'ArrowUp') active = (active - 1 + matches.length) % matches.length;
		else if ((e.key === 'Enter' && !e.ctrlKey && !e.metaKey) || e.key === 'Tab') onpick(matches[active]);
		else return false;
		return true;
	}
</script>

<div class="bg-popover absolute bottom-full left-0 z-20 mb-1 w-full max-w-md overflow-hidden rounded-md border shadow-md" role="listbox" aria-label="Saved replies">
	{#each matches as r, i (r.id)}
		<button
			type="button"
			role="option"
			aria-selected={i === active}
			class={cn('block w-full px-3 py-1.5 text-left text-sm', i === active ? 'bg-accent' : 'hover:bg-accent/60')}
			onmousedown={(e) => {
				e.preventDefault();
				onpick(r);
			}}
			onmouseenter={() => (active = i)}
		>
			<code class="text-primary text-xs">/{r.shortcut}</code>
			<span class="ml-1 font-medium">{r.title}</span>
			<span class="text-muted-foreground block truncate text-xs">{r.body}</span>
		</button>
	{:else}
		<p class="text-muted-foreground px-3 py-2 text-sm">
			No saved reply matches “/{query}”. <a class="underline" href="/settings/replies">Add one</a>
		</p>
	{/each}
</div>
