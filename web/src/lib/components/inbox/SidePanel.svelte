<script lang="ts">
	import type { Conversation } from '#lib/types.js';
	import ContactPanel from './ContactPanel.svelte';
	import AIPanel from './AIPanel.svelte';
	import * as Tabs from '#lib/components/ui/tabs/index.js';

	let { conversation }: { conversation: Conversation } = $props();
	let tab = $state('contact');
</script>

<Tabs.Root bind:value={tab} class="flex h-full flex-col gap-0">
	<Tabs.List class="m-2 mb-0 grid h-8 grid-cols-2">
		<Tabs.Trigger value="contact" class="text-xs">Contact</Tabs.Trigger>
		<Tabs.Trigger value="ai" class="text-xs">AI</Tabs.Trigger>
	</Tabs.List>
	<Tabs.Content value="contact" class="min-h-0 flex-1"><ContactPanel {conversation} /></Tabs.Content>
	<Tabs.Content value="ai" class="min-h-0 flex-1"><AIPanel {conversation} /></Tabs.Content>
</Tabs.Root>
