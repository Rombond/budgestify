// A Split rule in words, for the screens that show one.
import { formatMoney } from '#lib/i18n/format.js';
import { t, type Key } from '#lib/i18n/index.svelte.js';
import { minorOf } from '#lib/ledger/money.js';
import { percentText, type SplitRule } from '#lib/sharing/split.js';

/**
 * "Equal, between Ann and Bob" / "Fixed shares: Ann 60 %, Bob 40 %". `name` turns an id into a name; a rule with
 * no ids is everyone.
 */
export function splitRuleText(
	rule: SplitRule,
	name: (id: string) => string,
	decimal: '.' | ','
): string {
	const kind = t(`split.kind.${rule.kind}` as Key);
	if (rule.shares?.length) {
		const parts = rule.shares.map((s) => {
			if (s.basisPoints !== undefined)
				return `${name(s.memberId)} ${percentText(s.basisPoints, decimal)} %`;
			return s.amount
				? `${name(s.memberId)} ${formatMoney(minorOf(s.amount), s.amount.currency)}`
				: name(s.memberId);
		});
		return `${kind}: ${parts.join(', ')}`;
	}
	if (rule.memberIds?.length)
		return t('split.summary.between', { kind, names: rule.memberIds.map(name).join(', ') });
	return t('split.summary.everyone', { kind });
}
