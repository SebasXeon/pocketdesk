import { redirect } from '@sveltejs/kit';
import { auth } from '#lib/auth.svelte.js';

export async function load({ url }) {
	if (!auth.valid) {
		redirect(307, '/login?next=' + encodeURIComponent(url.pathname));
	}
}
