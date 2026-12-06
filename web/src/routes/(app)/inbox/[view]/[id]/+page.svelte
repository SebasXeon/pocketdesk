<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { page } from '$app/state';
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import Bot from '@lucide/svelte/icons/bot';
	import Hand from '@lucide/svelte/icons/hand';
	import PanelRight from '@lucide/svelte/icons/panel-right';
	import UserRound from '@lucide/svelte/icons/user-round';
	import { pb, pd, errorMessage, type User } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import type { Conversation, Status } from '#lib/types.js';
	import Thread from '#lib/components/inbox/Thread.svelte';
	import Composer from '#lib/components/inbox/Composer.svelte';
	import ContactPanel from '#lib/components/inbox/ContactPanel.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';

	const id = $derived(page.params.id ?? '');
	const view = $derived(page.params.view ?? 'mine');

	let conv = $state<Conversation | null>(null);
	let error = $state('');
	let users = $state<User[]>([]);
	let panelOpen = $state(false);

	const expand = 'contact,inbox,assignee,ai_agent';

	$effect(() => {
		const cid = id;
		conv = null;
		error = '';
		pb.collection('conversations')
			.getOne<Conversation>(cid, { expand })
			.then((c) => {
				if (cid !== id) return;
				conv = c;
				if (c.unread_count > 0) pd(`/conversations/${cid}/read`, { method: 'POST' }).catch(() => {});
			})
			.catch((err) => (error = errorMessage(err)));

		let stale = false;
		let unsub: (() => Promise<void>) | undefined;
		pb.collection('conversations')
			.subscribe<Conversation>(cid, (e) => {
				if (e.action === 'update') conv = e.record;
			}, { expand })
			.then((u) => {
				if (stale) u();
				else unsub = u;
			})
			.catch(() => {});
		return () => {
			stale = true;
			unsub?.();
		};
	});

	$effect(() => {
		pb.collection('users')
			.getFullList<User>({ sort: 'name' })
			.then((u) => (users = u))
			.catch(() => {});
	});

	async function act(path: string, body: Record<string, unknown>) {
		try {
			const c = await pd<Conversation>(`/conversations/${id}/${path}`, { body });
			if (conv) conv = { ...conv, ...c, expand: conv.expand };
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	const statuses: { value: Status; label: string }[] = [
		{ value: 'open', label: 'Open' },
		{ value: 'pending', label: 'Pending' },
		{ value: 'resolved', label: 'Resolved' }
	];
	const assigneeName = $derived(
		conv?.assignee ? (users.find((u) => u.id === conv?.assignee)?.name ?? 'Assigned') : 'Unassigned'
	);
</script>

{#if error}
	<p class="text-destructive p-4 text-sm">{error}</p>
{:else if conv}
	<div class="flex h-full">
		<div class="flex min-w-0 flex-1 flex-col">
			<header class="flex flex-wrap items-center gap-2 border-b px-3 py-2">
				<Button variant="ghost" size="icon-sm" href="/inbox/{view}" class="md:hidden" aria-label="Back to the list">
					<ArrowLeft />
				</Button>
				<div class="min-w-0">
					<h1 class="truncate font-semibold">{conv.expand?.contact?.name || 'Contact'}</h1>
					<p class="text-muted-foreground truncate text-xs">
						{conv.expand?.contact?.phone ? '+' + conv.expand.contact.phone : 'No phone yet'} · {conv.expand?.inbox?.name}
					</p>
				</div>
				{#if conv.needs_human}<Badge variant="outline" class="border-warning text-warning gap-1"><Hand class="size-3" />Needs human</Badge>{/if}

				<div class="ml-auto flex flex-wrap items-center gap-1">
					{#if conv.ai_agent}
						{#if conv.ai_paused}
							<Button size="sm" variant="outline" onclick={() => act('ai', { paused: false })}><Bot /> Resume AI</Button>
						{:else}
							<Button size="sm" variant="outline" onclick={() => act('ai', { paused: true })}><Hand /> Take over</Button>
						{/if}
					{/if}

					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props })}
								<Button {...props} size="sm" variant="outline"><UserRound /> {assigneeName}</Button>
							{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end">
							{#if auth.user}
								<DropdownMenu.Item onSelect={() => act('assign', { user_id: auth.user?.id })}>Assign to me</DropdownMenu.Item>
							{/if}
							<DropdownMenu.Item onSelect={() => act('assign', { user_id: '' })}>Unassign</DropdownMenu.Item>
							<DropdownMenu.Separator />
							{#each users as u (u.id)}
								<DropdownMenu.Item onSelect={() => act('assign', { user_id: u.id })}>{u.name || u.email}</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>

					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props })}
								<Button {...props} size="sm" variant={conv?.status === 'resolved' ? 'secondary' : 'default'}>
									{statuses.find((s) => s.value === conv?.status)?.label}
								</Button>
							{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end">
							{#each statuses as s (s.value)}
								<DropdownMenu.Item onSelect={() => act('status', { status: s.value })}>{s.label}</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>

					<Button size="icon-sm" variant="ghost" class="xl:hidden" aria-label="Contact details" onclick={() => (panelOpen = true)}>
						<PanelRight />
					</Button>
				</div>
			</header>
			<div class="min-h-0 flex-1">
				<Thread conversationId={conv.id} />
			</div>
			<Composer conversation={conv} />
		</div>
		<aside class="hidden w-80 shrink-0 border-l xl:block">
			<ContactPanel conversation={conv} />
		</aside>
	</div>
	<Sheet.Root bind:open={panelOpen}>
		<Sheet.Content side="right" class="w-80 p-0">
			<Sheet.Title class="sr-only">Contact details</Sheet.Title>
			<ContactPanel conversation={conv} />
		</Sheet.Content>
	</Sheet.Root>
{:else}
	<p class="text-muted-foreground p-4 text-sm">Loading…</p>
{/if}
