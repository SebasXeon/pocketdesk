<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { page } from '$app/state';
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import { pb, errorMessage } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import { isBSUID, relativeTime } from '#lib/format.js';
	import type { Contact, Conversation, Identity } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Card from '#lib/components/ui/card/index.js';

	const id = $derived(page.params.id ?? '');
	let contact = $state<Contact | null>(null);
	let identities = $state<Identity[]>([]);
	let conversations = $state<Conversation[]>([]);
	let form = $state({ name: '', email: '', notes: '', blocked: false });
	let error = $state('');

	$effect(() => {
		const cid = id;
		(async () => {
			try {
				const c = await pb.collection('contacts').getOne<Contact>(cid);
				contact = c;
				form = { name: c.name, email: c.email, notes: c.notes, blocked: c.blocked };
				identities = await pb.collection('contact_identities').getFullList<Identity>({
					filter: pb.filter('contact = {:cid}', { cid })
				});
				conversations = await pb.collection('conversations').getFullList<Conversation>({
					filter: pb.filter('contact = {:cid}', { cid }),
					sort: '-last_message_at',
					expand: 'inbox'
				});
			} catch (err) {
				error = errorMessage(err);
			}
		})();
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		try {
			contact = await pb.collection('contacts').update<Contact>(id, $state.snapshot(form));
			toast.success('Contact saved');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<div class="mx-auto flex h-full max-w-4xl flex-col gap-4 overflow-y-auto p-6">
	<a href="/contacts" class="text-muted-foreground flex items-center gap-1 text-sm hover:underline"><ArrowLeft class="size-4" /> Contacts</a>
	{#if error}
		<p class="text-destructive text-sm">{error}</p>
	{:else if contact}
		<h1 class="text-xl font-semibold">{contact.name || 'Contact'}</h1>
		<div class="grid gap-4 md:grid-cols-2">
			<Card.Root>
				<Card.Header><Card.Title>Details</Card.Title></Card.Header>
				<Card.Content>
					<form class="grid gap-3" onsubmit={save}>
						<div class="grid gap-1"><Label for="name">Name</Label><Input id="name" bind:value={form.name} /></div>
						<div class="grid gap-1">
							<Label for="phone">Phone</Label>
							<Input id="phone" value={contact.phone ? '+' + contact.phone : ''} disabled />
							<p class="text-muted-foreground text-xs">Set from WhatsApp; it cannot be edited.</p>
						</div>
						<div class="grid gap-1"><Label for="email">Email</Label><Input id="email" type="email" bind:value={form.email} /></div>
						<div class="grid gap-1"><Label for="notes">Notes</Label><Textarea id="notes" rows={4} bind:value={form.notes} /></div>
						<div class="flex items-center gap-2">
							<Switch id="blocked" bind:checked={form.blocked} />
							<Label for="blocked">Blocked (incoming messages are dropped)</Label>
						</div>
						<Button type="submit" class="justify-self-start">Save</Button>
					</form>
				</Card.Content>
			</Card.Root>
			<div class="grid content-start gap-4">
				<Card.Root>
					<Card.Header><Card.Title>WhatsApp identities</Card.Title></Card.Header>
					<Card.Content class="grid gap-1">
						{#each identities as i (i.id)}
							<div class="flex items-center gap-2 text-sm">
								<code>{isBSUID(i.identifier) ? i.identifier : '+' + i.identifier}</code>
								<Badge variant="outline">{isBSUID(i.identifier) ? 'BSUID' : 'Phone'}</Badge>
							</div>
						{:else}
							<p class="text-muted-foreground text-sm">None.</p>
						{/each}
					</Card.Content>
				</Card.Root>
				<Card.Root>
					<Card.Header><Card.Title>Conversations</Card.Title></Card.Header>
					<Card.Content class="grid gap-1">
						{#each conversations as c (c.id)}
							<a href="/inbox/all/{c.id}" class="hover:bg-accent rounded px-1 py-1 text-sm">
								<span class="text-muted-foreground text-xs">{c.expand?.inbox?.name} · {c.status} · {relativeTime(c.last_message_at)}</span>
								<span class="block truncate">{c.last_message_preview}</span>
							</a>
						{:else}
							<p class="text-muted-foreground text-sm">None.</p>
						{/each}
					</Card.Content>
				</Card.Root>
				{#if auth.isAdmin}
					<p class="text-muted-foreground text-xs">Deleting a contact also deletes its conversations; use the admin dashboard for that.</p>
				{/if}
			</div>
		</div>
	{:else}
		<p class="text-muted-foreground text-sm">Loading…</p>
	{/if}
</div>
