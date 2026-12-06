<script lang="ts">
	import { page } from '$app/state';
	import ConversationList from '#lib/components/inbox/ConversationList.svelte';
	import { cn } from '#lib/utils.js';

	let { children } = $props();
	const view = $derived(page.params.view ?? 'mine');
	const selected = $derived(page.params.id);
</script>

<svelte:head><title>Inbox · PocketDesk</title></svelte:head>

<div class="flex h-full">
	<!-- On small screens the list and the conversation take turns. -->
	<aside class={cn('w-full shrink-0 border-r md:w-80 lg:w-96', selected && 'hidden md:block')}>
		<ConversationList {view} {selected} />
	</aside>
	<section class={cn('min-w-0 flex-1', !selected && 'hidden md:block')}>
		{@render children()}
	</section>
</div>
