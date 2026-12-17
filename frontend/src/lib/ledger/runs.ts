// Categorisation runs from the screens: start one, tell the User what it did with an Undo, put one back.
import { toast } from 'svelte-sonner';
import { api } from '#lib/api/client.js';
import type { components } from '#lib/api/schema.js';
import { t } from '#lib/i18n/index.svelte.js';
import { request, type Result } from './request.js';

export type RunInput = components['schemas']['CategorisationRunInput'];
export type RunResult = components['schemas']['CategorisationRunResult'];
export type UndoResult = components['schemas']['CategorisationUndoResult'];

/** How long the "N lines categorised, Undo" toast stays, in milliseconds. */
const UNDO_TOAST_MS = 12_000;

export function createRun(body: RunInput): Promise<Result<RunResult>> {
	return request(api.POST('/categorisation/runs', { body }));
}

/** Creates a rule "this Merchant goes to this category" (for a group accepted line by line). */
export function createMerchantRule(
	body: components['schemas']['CategorisationRuleInput']
): Promise<Result<components['schemas']['CategorisationRule']>> {
	return request(api.POST('/categorisation-rules', { body }));
}

export function undoRun(runId: string): Promise<Result<UndoResult>> {
	return request(api.POST('/categorisation/runs/{runId}/undo', { params: { path: { runId } } }));
}

/** Tells the User the outcome of an undo (and that edited lines were kept). */
export function announceUndo(res: UndoResult): void {
	toast.success(
		res.keptChanged > 0
			? t('review.undone.kept', { reverted: res.reverted, kept: res.keptChanged })
			: t('review.undone', { reverted: res.reverted })
	);
}

/** What a run did, for the message that tells the User about it. */
export type RunKind = 'categorise' | 'share';

/**
 * Tells the User what one or several runs did (a request cut in pieces is several): a toast with Undo, which puts
 * every run back, when something changed, otherwise that nothing changed. `onundone` runs after an undo so the
 * screen can reload. A `share` run says what it shared — with a Household (`household`), or private again —
 * instead of “categorised”, and why it left lines aside.
 */
export function announceRuns(
	results: RunResult[],
	onundone: () => void,
	kind: RunKind = 'categorise',
	household?: string
): void {
	const categorised = results.reduce((n, r) => n + r.categorised, 0);
	const skipped = results.reduce((n, r) => n + r.skipped, 0);
	const truncated = results.some((r) => r.truncated);
	const rules = results.reduce((n, r) => n + (r.rulesCreated ?? 0), 0);
	const rulesFailed = results.reduce((n, r) => n + (r.rulesFailed ?? 0), 0);
	const ids = results.flatMap((r) => (r.runId ? [r.runId] : []));
	if (ids.length === 0 || categorised === 0) {
		if (kind === 'share') {
			// nothing changed: say why the lines were left aside, not a category reason
			toast.info(
				skipped > 0 ? t('sharing.skipped', { skipped }) : t('review.nothing', { skipped })
			);
			return;
		}
		if (rulesFailed > 0) toast.error(t('review.ruleFailed'));
		toast.info(
			t('review.nothing', { skipped }) +
				(rules > 0 ? ' ' + t('review.ruleCreated', { count: rules }) : '')
		);
		return;
	}
	let message =
		kind === 'share'
			? household !== undefined
				? t('sharing.done.with', { count: categorised, household })
				: t('sharing.done.private', { count: categorised })
			: skipped > 0
				? t('review.done.skipped', { count: categorised, skipped })
				: t('review.done', { count: categorised });
	if (kind === 'share' && skipped > 0) message += ', ' + t('sharing.skipped', { skipped });
	if (rules > 0) message += ' ' + t('review.ruleCreated', { count: rules });
	if (rulesFailed > 0) message += ' ' + t('review.ruleFailed');
	if (truncated) message += ' ' + t('review.truncated');
	toast.success(message, {
		duration: UNDO_TOAST_MS,
		action: {
			label: t('review.undo'),
			onClick: () => {
				void undoAll(ids).then((u) => {
					if (u.ok) {
						announceUndo(u.data);
						onundone();
					} else toast.error(u.message);
				});
			}
		}
	});
}

/** Tells the User what one run did (see announceRuns). */
export function announceRun(
	res: RunResult,
	onundone: () => void,
	kind: RunKind = 'categorise',
	household?: string
): void {
	announceRuns([res], onundone, kind, household);
}

/** Undoes runs one after the other, adding up what was put back; stops at the first failure. */
async function undoAll(ids: string[]): Promise<Result<UndoResult>> {
	const total: UndoResult = { reverted: 0, keptChanged: 0 };
	for (const id of ids) {
		const res = await undoRun(id);
		if (!res.ok) return res;
		total.reverted += res.data.reverted;
		total.keptChanged += res.data.keptChanged;
	}
	return { ok: true, data: total };
}
