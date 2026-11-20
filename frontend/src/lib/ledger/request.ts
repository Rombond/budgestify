// One way for the ledger screens to call the API: a result with the data, or a translated message for the User
// (the API's {code, message} error mapped by errorMessage; a network failure as error.network).
import { t } from '#lib/i18n/index.svelte.js';
import { errorMessage } from '#lib/session.svelte.js';

export type Result<T> =
	| { ok: true; data: T }
	| {
			ok: false;
			message: string;
			status: number;
			code?: string;
			detail?: string;
			/** Why a move was refused (account_move_blocked). */
			reason?: string;
	  };

type Answer<T> = {
	data?: T;
	error?: { code?: string; message?: string; reason?: string };
	response: Response;
};

export async function request<T>(call: Promise<Answer<T>>): Promise<Result<T>> {
	try {
		const { data, error, response } = await call;
		if (response.ok) return { ok: true, data: data as T };
		return {
			ok: false,
			message: errorMessage(error?.code, response),
			status: response.status,
			code: error?.code,
			detail: error?.message,
			reason: error?.reason
		};
	} catch {
		return { ok: false, message: t('error.network'), status: 0 };
	}
}
