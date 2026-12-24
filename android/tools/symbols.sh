#!/bin/sh
# Downloads the Material Symbols (rounded, Apache-2.0) listed below into app/src/main/res/drawable as ic_<name>.xml.
# To add an icon: add its name from https://fonts.google.com/icons, run this, commit the new file.
set -eu
cd "$(dirname "$0")/../app/src/main/res/drawable"
from=https://fonts.gstatic.com/s/i/short-term/release/materialsymbolsrounded
fetch() {
	[ -f "$3" ] && return
	curl -sf "$from/$1/$2/24px.xml" | sed '/android:tint=/d; s|android:viewportHeight="\([0-9]*\)"$|android:viewportHeight="\1">|' | sed 's|>>|>|' >"$3.part" && mv "$3.part" "$3" || { rm -f "$3.part"; echo "missing: $1" >&2; }
}
for name in \
	home swap_horiz savings account_balance group \
	add close check more_vert arrow_back arrow_forward chevron_right chevron_left expand_more search tune delete edit \
	arrow_upward arrow_downward drag_handle visibility visibility_off open_in_new content_copy share info refresh cancel \
	sell label auto_awesome event event_repeat repeat check_circle error warning link link_off cloud_off help history \
	person lock lock_open fingerprint dns qr_code logout notifications palette language shield key power category rule \
	account_tree call_split balance flight calculate speed bar_chart show_chart trending_up work cases \
	bolt wifi restaurant shopping_basket directions_car local_gas_station directions_bus cardiology verified_user \
	movie tv shopping_bag paid payments chair content_cut pets redeem receipt_long more_horiz school local_cafe build \
	fitness_center checkroom child_care fastfood credit_card account_balance_wallet handshake shopping_cart favorite \
	currency_bitcoin apartment storefront backspace inbox undo upload mail schedule send tag calendar_month done_all smartphone computer; do
	fetch "$name" default "ic_$name.xml" &
done
wait
for name in home savings account_balance group; do fetch "$name" fill1 "ic_${name}_filled.xml"; done
