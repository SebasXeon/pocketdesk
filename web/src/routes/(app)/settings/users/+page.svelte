<script lang="ts">
	import { toast } from 'svelte-sonner';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, errorMessage, type Role, type User } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';

	let users = $state<User[]>([]);
	let open = $state(false);
	let form = $state({ name: '', email: '', role: 'agent' as Role, password: '' });

	async function load() {
		try {
			users = await pb.collection('users').getFullList<User>({ sort: 'name' });
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
	$effect(() => {
		load();
	});

	async function create(e: SubmitEvent) {
		e.preventDefault();
		try {
			await pb.collection('users').create({
				...$state.snapshot(form),
				passwordConfirm: form.password,
				emailVisibility: true,
				available: true
			});
			open = false;
			form = { name: '', email: '', role: 'agent', password: '' };
			load();
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function setRole(u: User, role: Role) {
		try {
			await pb.collection('users').update(u.id, { role });
			load();
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function remove(u: User) {
		if (!confirm(`Delete ${u.email}? Their conversations become unassigned.`)) return;
		try {
			await pb.collection('users').delete(u.id);
			load();
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>Users · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-4 flex items-center">
		<h1 class="text-xl font-semibold">Users</h1>
		<Button class="ml-auto" size="sm" onclick={() => (open = true)}><Plus /> New user</Button>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Name</Table.Head>
				<Table.Head>Email</Table.Head>
				<Table.Head>Role</Table.Head>
				<Table.Head></Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each users as u (u.id)}
				<Table.Row>
					<Table.Cell class="font-medium">{u.name || '—'}</Table.Cell>
					<Table.Cell>{u.email}</Table.Cell>
					<Table.Cell><Badge variant={u.role === 'admin' ? 'default' : 'secondary'}>{u.role}</Badge></Table.Cell>
					<Table.Cell class="text-right">
						{#if u.id !== auth.user?.id}
							<DropdownMenu.Root>
								<DropdownMenu.Trigger>
									{#snippet child({ props })}<Button {...props} size="sm" variant="ghost">Manage</Button>{/snippet}
								</DropdownMenu.Trigger>
								<DropdownMenu.Content align="end">
									{#if u.role === 'agent'}
										<DropdownMenu.Item onSelect={() => setRole(u, 'admin')}>Make admin</DropdownMenu.Item>
									{:else}
										<DropdownMenu.Item onSelect={() => setRole(u, 'agent')}>Make agent</DropdownMenu.Item>
									{/if}
									<DropdownMenu.Item class="text-destructive" onSelect={() => remove(u)}>Delete</DropdownMenu.Item>
								</DropdownMenu.Content>
							</DropdownMenu.Root>
						{/if}
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title>New user</Dialog.Title>
			<Dialog.Description>Agents work the inbox. Admins also manage inboxes, AI and automations.</Dialog.Description>
		</Dialog.Header>
		<form class="grid gap-3" onsubmit={create}>
			<div class="grid gap-1"><Label for="n">Name</Label><Input id="n" required bind:value={form.name} /></div>
			<div class="grid gap-1"><Label for="e">Email</Label><Input id="e" type="email" required bind:value={form.email} /></div>
			<div class="grid gap-1">
				<Label for="r">Role</Label>
				<select id="r" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.role}>
					<option value="agent">Agent</option>
					<option value="admin">Admin</option>
				</select>
			</div>
			<div class="grid gap-1">
				<Label for="p">Password</Label>
				<Input id="p" type="password" autocomplete="new-password" minlength={8} required bind:value={form.password} />
				<p class="text-muted-foreground text-xs">At least 8 characters. Share it with them privately.</p>
			</div>
			<Dialog.Footer><Button type="submit">Create</Button></Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
