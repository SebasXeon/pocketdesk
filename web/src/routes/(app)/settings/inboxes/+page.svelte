<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, errorMessage } from '#lib/pb.js';
	import type { Inbox } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';

	let inboxes = $state<Inbox[]>([]);
	let open = $state(false);
	let form = $state({ name: '', phone_number_id: '', waba_id: '' });

	$effect(() => {
		pb.collection('inboxes')
			.getFullList<Inbox>({ sort: 'name' })
			.then((r) => (inboxes = r))
			.catch((err) => toast.error(errorMessage(err)));
	});

	async function create(e: SubmitEvent) {
		e.preventDefault();
		try {
			const r = await pb.collection('inboxes').create<Inbox>({ ...$state.snapshot(form), enabled: true });
			open = false;
			goto(`/settings/inboxes/${r.id}`);
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>Inboxes · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-4 flex items-center">
		<h1 class="text-xl font-semibold">WhatsApp inboxes</h1>
		<Button class="ml-auto" size="sm" onclick={() => (open = true)}><Plus /> New inbox</Button>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Name</Table.Head>
				<Table.Head>Phone</Table.Head>
				<Table.Head>Phone number ID</Table.Head>
				<Table.Head>State</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each inboxes as i (i.id)}
				<Table.Row>
					<Table.Cell><a class="font-medium hover:underline" href="/settings/inboxes/{i.id}">{i.name}</a></Table.Cell>
					<Table.Cell>{i.display_phone || '—'}</Table.Cell>
					<Table.Cell><code class="text-xs">{i.phone_number_id}</code></Table.Cell>
					<Table.Cell>
						{#if i.auth_error}<Badge variant="destructive">Token rejected</Badge>
						{:else if i.enabled}<Badge variant="secondary">Enabled</Badge>
						{:else}<Badge variant="outline">Disabled</Badge>{/if}
					</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={4} class="text-muted-foreground">No inboxes yet. Add your WhatsApp number to start.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title>New WhatsApp inbox</Dialog.Title>
			<Dialog.Description>Find these IDs in Meta's WhatsApp Manager, under API Setup.</Dialog.Description>
		</Dialog.Header>
		<form class="grid gap-3" onsubmit={create}>
			<div class="grid gap-1"><Label for="n">Name</Label><Input id="n" required bind:value={form.name} placeholder="Support" /></div>
			<div class="grid gap-1"><Label for="p">Phone number ID</Label><Input id="p" required bind:value={form.phone_number_id} /></div>
			<div class="grid gap-1"><Label for="w">WhatsApp Business Account ID</Label><Input id="w" required bind:value={form.waba_id} /></div>
			<Dialog.Footer><Button type="submit">Create</Button></Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
