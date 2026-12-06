// PocketBase client, auth state and the /api/pd helper.
import PocketBase, { ClientResponseError, type RecordModel } from 'pocketbase';

export const pb = new PocketBase('/');
// Several lists load the same collections at once; never cancel them.
pb.autoCancellation(false);

export type Role = 'admin' | 'agent';

export interface User extends RecordModel {
	name: string;
	email: string;
	role: Role;
	available: boolean;
	avatar: string;
}


/** pd calls a custom /api/pd route and returns its JSON. */
export function pd<T = unknown>(
	path: string,
	opts: { method?: string; body?: unknown } = {}
): Promise<T> {
	return pb.send<T>('/api/pd' + path, {
		method: opts.method ?? (opts.body === undefined ? 'GET' : 'POST'),
		body: opts.body as Record<string, unknown> | FormData | undefined
	});
}

/** errorMessage turns any thrown value into text for a toast. */
export function errorMessage(err: unknown): string {
	if (err instanceof ClientResponseError) {
		const fields = Object.entries(err.response?.data ?? {})
			.map(([k, v]) => `${k}: ${(v as { message?: string })?.message ?? v}`)
			.join(', ');
		return fields ? `${err.message} (${fields})` : err.message;
	}
	return err instanceof Error ? err.message : String(err);
}

/** fileToken returns a short-lived token for protected files, cached briefly. */
let tokenCache: { token: string; at: number } | null = null;
export async function fileToken(): Promise<string> {
	if (tokenCache && Date.now() - tokenCache.at < 60_000) return tokenCache.token;
	const token = await pb.files.getToken();
	tokenCache = { token, at: Date.now() };
	return token;
}
