import { redirect } from '@sveltejs/kit';
import { auth } from '#lib/auth.svelte.js';

export function load() {
	redirect(307, auth.valid ? '/inbox/mine' : '/login');
}
