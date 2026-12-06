<script lang="ts">
	import { page } from '$app/state';
	import { auth } from '#lib/auth.svelte.js';
	import { cn } from '#lib/utils.js';

	let { children } = $props();
	const links = [
		{ href: '/settings/inboxes', label: 'WhatsApp inboxes' },
		{ href: '/settings/users', label: 'Users' },
		{ href: '/settings/general', label: 'General' }
	];
</script>

<div class="flex h-full">
	<nav class="w-52 shrink-0 border-r p-3">
		<h2 class="mb-2 px-2 font-semibold">Settings</h2>
		{#each links as l (l.href)}
			<a
				href={l.href}
				class={cn('hover:bg-accent block rounded px-2 py-1 text-sm', page.url.pathname.startsWith(l.href) && 'bg-accent font-medium')}
				>{l.label}</a
			>
		{/each}
	</nav>
	<div class="min-w-0 flex-1 overflow-y-auto">
		{#if auth.isAdmin}
			{@render children()}
		{:else}
			<p class="text-muted-foreground p-6 text-sm">Only admins can change settings.</p>
		{/if}
	</div>
</div>
