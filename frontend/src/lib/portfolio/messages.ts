// The message of a failed Operation change: a 409 is about quantities only when the server says so.
import { t } from '#lib/i18n/index.svelte.js';
import { isOversell } from './format.js';

export function conflictMessage(res: {
	status: number;
	code?: string;
	detail?: string;
	message: string;
}): string {
	if (res.status !== 409 || res.code === 'positions_from_connector') return res.message;
	return isOversell(res.detail) ? t('invest.error.oversell') : t('invest.error.conflict');
}
