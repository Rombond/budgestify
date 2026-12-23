// The icon and the hue a category is drawn with, so a line says what it is about before it is read. Decided by
// the client: a seeded category by its key, one a User named by the words of its name, any other by its parent.
import type { Component } from 'svelte';
import type { components } from '#lib/api/schema.js';
import BabyIcon from '@lucide/svelte/icons/baby';
import BanknoteIcon from '@lucide/svelte/icons/banknote';
import BusIcon from '@lucide/svelte/icons/bus';
import CarIcon from '@lucide/svelte/icons/car';
import CircleQuestionMarkIcon from '@lucide/svelte/icons/circle-question-mark';
import ClapperboardIcon from '@lucide/svelte/icons/clapperboard';
import CoffeeIcon from '@lucide/svelte/icons/coffee';
import CoinsIcon from '@lucide/svelte/icons/coins';
import DumbbellIcon from '@lucide/svelte/icons/dumbbell';
import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
import FuelIcon from '@lucide/svelte/icons/fuel';
import GiftIcon from '@lucide/svelte/icons/gift';
import GraduationCapIcon from '@lucide/svelte/icons/graduation-cap';
import HammerIcon from '@lucide/svelte/icons/hammer';
import HandCoinsIcon from '@lucide/svelte/icons/hand-coins';
import HeartPulseIcon from '@lucide/svelte/icons/heart-pulse';
import HouseIcon from '@lucide/svelte/icons/house';
import KeyRoundIcon from '@lucide/svelte/icons/key-round';
import LandmarkIcon from '@lucide/svelte/icons/landmark';
import PawPrintIcon from '@lucide/svelte/icons/paw-print';
import PiggyBankIcon from '@lucide/svelte/icons/piggy-bank';
import PlaneIcon from '@lucide/svelte/icons/plane';
import ReceiptTextIcon from '@lucide/svelte/icons/receipt-text';
import ScissorsIcon from '@lucide/svelte/icons/scissors';
import ShieldCheckIcon from '@lucide/svelte/icons/shield-check';
import ShirtIcon from '@lucide/svelte/icons/shirt';
import ShoppingBagIcon from '@lucide/svelte/icons/shopping-bag';
import ShoppingBasketIcon from '@lucide/svelte/icons/shopping-basket';
import SofaIcon from '@lucide/svelte/icons/sofa';
import TagIcon from '@lucide/svelte/icons/tag';
import TvIcon from '@lucide/svelte/icons/tv';
import UtensilsCrossedIcon from '@lucide/svelte/icons/utensils-crossed';
import UtensilsIcon from '@lucide/svelte/icons/utensils';
import WifiIcon from '@lucide/svelte/icons/wifi';
import ZapIcon from '@lucide/svelte/icons/zap';

type Category = components['schemas']['Category'];

/** The hues of `layout.css` (`--hue-<name>`, `-ink`, `-solid`). */
export type Hue =
	'green' | 'orange' | 'blue' | 'yellow' | 'violet' | 'teal' | 'pink' | 'red' | 'slate';
export type CategoryLook = { icon: Component; hue: Hue };

const look = (icon: Component, hue: Hue): CategoryLook => ({ icon, hue });

/** A line without a category, or whose category this client does not know. */
export const NO_CATEGORY = look(CircleQuestionMarkIcon, 'slate');

const SEEDED: Record<string, CategoryLook> = {
	housing: look(HouseIcon, 'blue'),
	rent: look(KeyRoundIcon, 'blue'),
	utilities: look(ZapIcon, 'yellow'),
	internet_phone: look(WifiIcon, 'violet'),
	food: look(UtensilsCrossedIcon, 'orange'),
	groceries: look(ShoppingBasketIcon, 'green'),
	restaurants: look(UtensilsIcon, 'orange'),
	transport: look(CarIcon, 'red'),
	fuel: look(FuelIcon, 'red'),
	public_transport: look(BusIcon, 'blue'),
	health: look(HeartPulseIcon, 'violet'),
	insurance: look(ShieldCheckIcon, 'teal'),
	leisure: look(ClapperboardIcon, 'pink'),
	subscriptions: look(TvIcon, 'pink'),
	travel: look(PlaneIcon, 'teal'),
	shopping: look(ShoppingBagIcon, 'yellow'),
	income: look(CoinsIcon, 'yellow'),
	salary: look(BanknoteIcon, 'green'),
	home: look(SofaIcon, 'blue'),
	personal_care: look(ScissorsIcon, 'pink'),
	pets: look(PawPrintIcon, 'orange'),
	gifts: look(GiftIcon, 'pink'),
	taxes: look(LandmarkIcon, 'slate'),
	bank_fees: look(ReceiptTextIcon, 'slate'),
	other: look(EllipsisIcon, 'slate'),
	education: look(GraduationCapIcon, 'violet'),
	cash: look(HandCoinsIcon, 'green'),
	// suggested subcategories that do not look like their parent
	'restaurants/cafe': look(CoffeeIcon, 'orange'),
	'transport/car_repair': look(HammerIcon, 'red'),
	'leisure/sport': look(DumbbellIcon, 'pink'),
	'shopping/clothes': look(ShirtIcon, 'yellow'),
	'home/diy': look(HammerIcon, 'blue'),
	'education/childcare': look(BabyIcon, 'violet')
};

/** The look of a seeded key, a suggested subcategory's ("restaurants/cafe") included. */
export const seedLook = (key: string): CategoryLook =>
	SEEDED[key] ?? SEEDED[key.split('/')[0]] ?? look(TagIcon, 'slate');

/** The beginnings of words (French and English, without accents) that tell what a category is; the first match wins. */
const WORDS: [RegExp, CategoryLook][] = (
	[
		['cafe|coffee|boulang|baker', look(CoffeeIcon, 'orange')],
		['epicer|grocer|courses|supermarch|marche', SEEDED.groceries],
		['resto|restau|dining|livraison|takeout', SEEDED.restaurants],
		['aliment|food|nourrit', SEEDED.food],
		['loyer|rent$|rents|hypothe|mortgage', SEEDED.rent],
		['electri|energie|energy|hydro|chauffag|heating|gaz$|eau$|water|utilit', SEEDED.utilities],
		['internet|telephon|phone|mobile|cellul|wifi', SEEDED.internet_phone],
		['essence|carbur|fuel|gas$', SEEDED.fuel],
		['bus|metro|train|transit|taxi|uber', SEEDED.public_transport],
		['auto|voiture|car$|cars|parking|stationn|transport', SEEDED.transport],
		['travaux|renov|repair|repar|bricol|entretien|mainten|meuble|furnit', look(HammerIcon, 'blue')],
		['maison|logement|housing|home', SEEDED.housing],
		['chien|chat$|chats|animal|animaux|pet$|pets|veto|veterin', look(PawPrintIcon, 'orange')],
		['enfant|bebe|garderie|creche|daycare|child|kid|baby', look(BabyIcon, 'pink')],
		['ecole|etude|school|formation|education|tuition', look(GraduationCapIcon, 'blue')],
		['sport|gym|fitness', look(DumbbellIcon, 'red')],
		['sante|health|pharma|medic|dentist|docteur|doctor', SEEDED.health],
		['assuranc|insuranc', SEEDED.insurance],
		['abonnem|subscri|stream', SEEDED.subscriptions],
		['voyage|vacance|travel|vacation|holiday|hotel', SEEDED.travel],
		['cadeau|gift|noel|don$|dons|donation', look(GiftIcon, 'pink')],
		['vetement|cloth|linge', look(ShirtIcon, 'violet')],
		['coiff|hair|beaute|beauty|cosmet', look(ScissorsIcon, 'pink')],
		['loisir|leisure|cinema|sortie|jeu|game|hobb|musique|music', SEEDED.leisure],
		['epargn|saving|invest|placem', look(PiggyBankIcon, 'teal')],
		['impot|tax|frais|fees|banque|bank', look(ReceiptTextIcon, 'slate')],
		['pret$|prets|loan|dette|debt|rembours|refund', look(HandCoinsIcon, 'teal')],
		['salaire|salary|paie|payroll|wage', SEEDED.salary],
		['revenu|income|prime|bonus|interet|dividend', SEEDED.income],
		['achat|shopping|magasin', SEEDED.shopping]
	] as [string, CategoryLook][]
).map(([starts, l]) => [new RegExp(`(?:^| )(?:${starts.replaceAll('$', '(?= |$)')})`), l]);

function byName(name: string): CategoryLook | undefined {
	const plain = name
		.normalize('NFD')
		.replace(/\p{M}/gu, '')
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, ' ');
	return WORDS.find(([re]) => re.test(plain))?.[1];
}

/** The look of every category of a tree, by id. A renamed seeded category follows its new name first. */
export function categoryLooks(
	tree: Category[],
	out = new Map<string, CategoryLook>(),
	parent?: CategoryLook
): Map<string, CategoryLook> {
	for (const c of tree) {
		const seeded = c.key ? SEEDED[c.key] : undefined;
		const own = c.nameCustom ? (byName(c.name) ?? seeded) : (seeded ?? byName(c.name));
		const found = own ?? parent ?? look(TagIcon, 'slate');
		out.set(c.id, found);
		categoryLooks(c.children, out, found);
	}
	return out;
}
