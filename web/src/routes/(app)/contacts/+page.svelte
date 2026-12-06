<script lang="ts">
	import Search from '@lucide/svelte/icons/search';
	import { pb, errorMessage } from '#lib/pb.js';
	import { relativeTime } from '#lib/format.js';
	import type { Contact } from '#lib/types.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	const PER = 50;
	let items = $state<Contact[]>([]);
	let pageNo = $state(1);
	let total = $state(0);
	let query = $state('');
	let error = $state('');

	let timer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const q = query.trim();
		const p = pageNo;
		clearTimeout(timer);
		timer = setTimeout(async () => {
			try {
				const res = await pb.collection('contacts').getList<Contact>(p, PER, {
					filter: q ? pb.filter('name ~ {:q} || phone ~ {:q} || email ~ {:q}', { q }) : '',
					sort: '-created'
				});
				items = res.items;
				total = res.totalItems;
				error = '';
			} catch (err) {
				error = errorMessage(err);
			}
		}, q ? 250 : 0);
	});
</script>

<svelte:head><title>Contacts · PocketDesk</title></svelte:head>

<div class="mx-auto flex h-full max-w-5xl flex-col gap-4 overflow-y-auto p-6">
	<div class="flex items-center gap-4">
		<h1 class="text-xl font-semibold">Contacts</h1>
		<span class="text-muted-foreground text-sm">{total}</span>
		<div class="relative ml-auto w-72">
			<Search class="text-muted-foreground absolute top-2 left-2 size-4" />
			<Input class="pl-8" placeholder="Search" bind:value={query} oninput={() => (pageNo = 1)} />
		</div>
	</div>
	{#if error}<p class="text-destructive text-sm">{error}</p>{/if}
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Name</Table.Head>
				<Table.Head>Phone</Table.Head>
				<Table.Head>Email</Table.Head>
				<Table.Head class="text-right">Added</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each items as c (c.id)}
				<Table.Row>
					<Table.Cell>
						<a class="font-medium hover:underline" href="/contacts/{c.id}">{c.name || 'Contact'}</a>
						{#if c.blocked}<Badge variant="destructive" class="ml-1">Blocked</Badge>{/if}
					</Table.Cell>
					<Table.Cell>{c.phone ? '+' + c.phone : '—'}</Table.Cell>
					<Table.Cell>{c.email || '—'}</Table.Cell>
					<Table.Cell class="text-muted-foreground text-right">{relativeTime(c.created)}</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={4} class="text-muted-foreground">No contacts.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
	{#if total > PER}
		<div class="flex items-center justify-end gap-2">
			<Button size="sm" variant="outline" disabled={pageNo === 1} onclick={() => pageNo--}>Previous</Button>
			<span class="text-sm">{pageNo} / {Math.ceil(total / PER)}</span>
			<Button size="sm" variant="outline" disabled={pageNo * PER >= total} onclick={() => pageNo++}>Next</Button>
		</div>
	{/if}
</div>
