<script lang="ts">
	import { onDestroy } from 'svelte';
	import Search from '@lucide/svelte/icons/search';
	import Bot from '@lucide/svelte/icons/bot';
	import Hand from '@lucide/svelte/icons/hand';
	import { pb, errorMessage } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import { VIEWS, viewFilter, relativeTime, initials } from '#lib/format.js';
	import type { Conversation } from '#lib/types.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Avatar from '#lib/components/ui/avatar/index.js';
	import { ScrollArea } from '#lib/components/ui/scroll-area/index.js';
	import { cn } from '#lib/utils.js';

	let { view, selected }: { view: string; selected?: string } = $props();

	let items = $state<Conversation[]>([]);
	let loading = $state(true);
	let error = $state('');
	let query = $state('');
	let now = $state(Date.now());

	const title = $derived(VIEWS.find((v) => v.id === view)?.label ?? 'Inbox');

	async function load() {
		const uid = auth.user?.id ?? '';
		let filter = viewFilter(view, uid);
		const q = query.trim();
		if (q) {
			filter +=
				' && ' +
				pb.filter('(contact.name ~ {:q} || contact.phone ~ {:q} || last_message_preview ~ {:q})', { q });
		}
		try {
			const res = await pb.collection('conversations').getList<Conversation>(1, 100, {
				filter,
				sort: view === 'resolved' ? '-resolved_at' : '-last_message_at',
				expand: 'contact,inbox,assignee'
			});
			items = res.items;
			error = '';
		} catch (err) {
			error = errorMessage(err);
		} finally {
			loading = false;
		}
	}

	// Reload when the view or search changes, debounced for typing.
	let timer: ReturnType<typeof setTimeout> | undefined;
	function schedule(ms = 250) {
		clearTimeout(timer);
		timer = setTimeout(load, ms);
	}
	$effect(() => {
		view;
		query;
		schedule(query ? 250 : 0);
	});

	// Any conversation change can move rows between views: reload the list.
	let unsubscribe: (() => Promise<void>) | undefined;
	pb.collection('conversations')
		.subscribe('*', () => schedule(150))
		.then((u) => (unsubscribe = u))
		.catch(() => {});
	const tick = setInterval(() => (now = Date.now()), 30_000);
	onDestroy(() => {
		clearTimeout(timer);
		clearInterval(tick);
		unsubscribe?.();
	});
</script>

<div class="flex h-full flex-col">
	<div class="border-b p-3">
		<div class="mb-2 flex items-center justify-between">
			<h2 class="font-semibold">{title}</h2>
		</div>
		<nav class="mb-2 flex flex-wrap gap-1" aria-label="Inbox views">
			{#each VIEWS as v (v.id)}
				<a
					href="/inbox/{v.id}"
					class={cn(
						'rounded-md px-2 py-0.5 text-xs',
						v.id === view ? 'bg-primary text-primary-foreground' : 'bg-muted hover:bg-accent'
					)}>{v.label}</a
				>
			{/each}
		</nav>
		<div class="relative">
			<Search class="text-muted-foreground absolute top-2 left-2 size-4" />
			<Input class="pl-8" placeholder="Search name, phone, message" bind:value={query} />
		</div>
	</div>
	<ScrollArea class="min-h-0 flex-1">
		{#if loading}
			<p class="text-muted-foreground p-4 text-sm">Loading…</p>
		{:else if error}
			<p class="text-destructive p-4 text-sm">{error}</p>
		{:else if items.length === 0}
			<p class="text-muted-foreground p-4 text-sm">No conversations here.</p>
		{/if}
		<ul>
			{#each items as c (c.id)}
				{@const contact = c.expand?.contact}
				<li>
					<a
						href="/inbox/{view}/{c.id}"
						class={cn(
							'hover:bg-accent flex gap-3 border-b px-3 py-2.5',
							selected === c.id && 'bg-accent'
						)}
					>
						<Avatar.Root class="size-9">
							<Avatar.Fallback class="text-xs">{initials(contact?.name ?? '')}</Avatar.Fallback>
						</Avatar.Root>
						<div class="min-w-0 flex-1">
							<div class="flex items-center gap-2">
								<span class={cn('truncate text-sm', c.unread_count > 0 ? 'font-semibold' : 'font-medium')}
									>{contact?.name || contact?.phone || 'Contact'}</span
								>
								<span class="text-muted-foreground ml-auto shrink-0 text-xs"
									>{relativeTime(c.last_message_at, now)}</span
								>
							</div>
							<div class="flex items-center gap-1.5">
								<p class="text-muted-foreground truncate text-xs">{c.last_message_preview || ' '}</p>
								<span class="ml-auto flex shrink-0 items-center gap-1">
									{#if c.needs_human}<Hand class="text-warning size-3.5" aria-label="Needs human" />{/if}
									{#if c.ai_agent && !c.ai_paused}<Bot class="text-primary size-3.5" aria-label="AI active" />{/if}
									{#if c.unread_count > 0}
										<Badge class="h-4 min-w-4 px-1 text-[10px]">{c.unread_count}</Badge>
									{/if}
								</span>
							</div>
							<div class="text-muted-foreground mt-0.5 flex gap-2 text-[11px]">
								<span class="truncate">{c.expand?.inbox?.name}</span>
								{#if c.expand?.assignee}<span class="truncate">· {c.expand.assignee.name || c.expand.assignee.email}</span>{/if}
								{#if c.status === 'pending'}<span>· pending</span>{/if}
							</div>
						</div>
					</a>
				</li>
			{/each}
		</ul>
	</ScrollArea>
</div>
