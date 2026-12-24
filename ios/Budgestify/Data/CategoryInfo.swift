import BudgestifyAPI
import SwiftUI

/// The nine hues of the design: a soft background, an ink on it, and a solid for bars and charts.
enum Hue {
    case green, orange, blue, yellow, violet, teal, pink, red, slate

    var soft: Color {
        switch self {
        case .green: .hueGreenSoft
        case .orange: .hueOrangeSoft
        case .blue: .hueBlueSoft
        case .yellow: .hueYellowSoft
        case .violet: .hueVioletSoft
        case .teal: .hueTealSoft
        case .pink: .huePinkSoft
        case .red: .hueRedSoft
        case .slate: .hueSlateSoft
        }
    }
    var ink: Color {
        switch self {
        case .green: .hueGreenInk
        case .orange: .hueOrangeInk
        case .blue: .hueBlueInk
        case .yellow: .hueYellowInk
        case .violet: .hueVioletInk
        case .teal: .hueTealInk
        case .pink: .huePinkInk
        case .red: .hueRedInk
        case .slate: .hueSlateInk
        }
    }
    var solid: Color {
        switch self {
        case .green: .hueGreenSolid
        case .orange: .hueOrangeSolid
        case .blue: .hueBlueSolid
        case .yellow: .hueYellowSolid
        case .violet: .hueVioletSolid
        case .teal: .hueTealSolid
        case .pink: .huePinkSolid
        case .red: .hueRedSolid
        case .slate: .hueSlateSolid
        }
    }

    /// People get a hue from their place in a list, the same everywhere.
    static func person(_ index: Int) -> Hue { [.green, .violet, .orange, .blue, .pink, .teal][index % 6] }
}

/// The symbol and the hue something is drawn with.
struct Look: Hashable {
    let symbol: String
    let hue: Hue

    init(_ symbol: String, _ hue: Hue) {
        self.symbol = symbol
        self.hue = hue
    }

    static let noCategory = Look("questionmark", .slate)
    static let transfer = Look("arrow.left.arrow.right", .slate)
}

/// A category as screens show it: its name in the reader's language, its look, and where it is in its tree.
struct CategoryInfo: Identifiable, Hashable {
    let id: String
    let householdID: String?
    let name: String
    let look: Look
    let isIncome: Bool
    /// The names from the top of the tree: "Loisirs", "Sport".
    let path: [String]
    let parentID: String?

    var fullName: String { path.joined(separator: " › ") }

    static func collect(_ tree: [API.Category], into all: inout [String: CategoryInfo], parent: CategoryInfo? = nil) {
        for category in tree {
            let name = category.displayName
            let seeded = category.key.flatMap { seededLooks[$0] }
            let named = lookByName(name)
            // a renamed seeded category follows its new name first, as in the web app
            let own = category.nameCustom ? named ?? seeded : seeded ?? named
            let info = CategoryInfo(
                id: category.id, householdID: category.householdId, name: name, look: own ?? parent?.look ?? Look("tag", .slate),
                isIncome: category.kind == .income, path: (parent?.path ?? []) + [name], parentID: category.parentId)
            all[category.id] = info
            collect(category.children, into: &all, parent: info)
        }
    }
}

extension API.Category {
    /// A seeded category follows the reader's language until a User renames it.
    var displayName: String {
        guard !nameCustom, let key else { return name }
        return Bundle.main.localizedString(forKey: "category.seed.\(key)", value: name, table: nil)
    }
}

/// The looks of the web app (`category-look.ts`), with SF Symbols.
private let seededLooks: [String: Look] = [
    "housing": Look("house", .blue), "rent": Look("key", .blue), "utilities": Look("bolt", .yellow),
    "internet_phone": Look("wifi", .violet), "food": Look("carrot", .orange), "groceries": Look("basket", .green),
    "restaurants": Look("fork.knife", .orange), "transport": Look("car", .red), "fuel": Look("fuelpump", .red),
    "public_transport": Look("bus", .blue), "health": Look("heart", .violet), "insurance": Look("checkmark.shield", .teal),
    "leisure": Look("movieclapper", .pink), "subscriptions": Look("tv", .pink), "travel": Look("airplane", .teal),
    "shopping": Look("bag", .yellow), "income": Look("dollarsign.circle", .yellow), "salary": Look("banknote", .green),
    "home": Look("sofa", .blue), "personal_care": Look("scissors", .pink), "pets": Look("pawprint", .orange), "gifts": Look("gift", .pink),
    "taxes": Look("building.columns", .slate), "bank_fees": Look("doc.text", .slate), "other": Look("ellipsis", .slate),
    "education": Look("graduationcap", .violet), "cash": Look("banknote", .green), "restaurants/cafe": Look("cup.and.saucer", .orange),
    "transport/car_repair": Look("wrench.adjustable", .red), "leisure/sport": Look("dumbbell", .pink),
    "shopping/clothes": Look("tshirt", .yellow), "home/diy": Look("hammer", .blue), "education/childcare": Look("figure.and.child.holdinghands", .violet),
]

/// The beginnings of words, in French and English without accents, that tell what a category is. The first match wins; "$" ends a word.
private let wordLooks: [(starts: [String], look: Look)] = [
    ("cafe|coffee|boulang|baker", Look("cup.and.saucer", .orange)),
    ("epicer|grocer|courses|supermarch|marche", Look("basket", .green)),
    ("resto|restau|dining|livraison|takeout", Look("fork.knife", .orange)),
    ("aliment|food|nourrit", Look("carrot", .orange)),
    ("loyer|rent$|rents|hypothe|mortgage", Look("key", .blue)),
    ("electri|energie|energy|hydro|chauffag|heating|gaz$|eau$|water|utilit", Look("bolt", .yellow)),
    ("internet|telephon|phone|mobile|cellul|wifi", Look("wifi", .violet)),
    ("essence|carbur|fuel|gas$", Look("fuelpump", .red)),
    ("bus|metro|train|transit|taxi|uber", Look("bus", .blue)),
    ("auto|voiture|car$|cars|parking|stationn|transport", Look("car", .red)),
    ("travaux|renov|repair|repar|bricol|entretien|mainten|meuble|furnit", Look("hammer", .blue)),
    ("maison|logement|housing|home", Look("house", .blue)),
    ("chien|chat$|chats|animal|animaux|pet$|pets|veto|veterin", Look("pawprint", .orange)),
    ("enfant|bebe|garderie|creche|daycare|child|kid|baby", Look("figure.and.child.holdinghands", .pink)),
    ("ecole|etude|school|formation|education|tuition", Look("graduationcap", .blue)),
    ("sport|gym|fitness", Look("dumbbell", .red)),
    ("sante|health|pharma|medic|dentist|docteur|doctor", Look("heart", .violet)),
    ("assuranc|insuranc", Look("checkmark.shield", .teal)),
    ("abonnem|subscri|stream", Look("tv", .pink)),
    ("voyage|vacance|travel|vacation|holiday|hotel", Look("airplane", .teal)),
    ("cadeau|gift|noel|don$|dons|donation", Look("gift", .pink)),
    ("vetement|cloth|linge", Look("tshirt", .violet)),
    ("coiff|hair|beaute|beauty|cosmet", Look("scissors", .pink)),
    ("loisir|leisure|cinema|sortie|jeu|game|hobb|musique|music", Look("movieclapper", .pink)),
    ("epargn|saving|invest|placem", Look("chart.line.uptrend.xyaxis", .teal)),
    ("impot|tax|frais|fees|banque|bank", Look("doc.text", .slate)),
    ("pret$|prets|loan|dette|debt|rembours|refund", Look("arrow.uturn.left.circle", .teal)),
    ("salaire|salary|paie|payroll|wage", Look("banknote", .green)),
    ("revenu|income|prime|bonus|interet|dividend", Look("dollarsign.circle", .yellow)),
    ("achat|shopping|magasin", Look("bag", .yellow)),
].map { (starts: $0.0.split(separator: "|").map(String.init), look: $0.1) }

private func lookByName(_ name: String) -> Look? {
    let words = name.folding(options: [.diacriticInsensitive, .caseInsensitive], locale: nil)
        .split { !($0.isASCII && ($0.isLetter || $0.isNumber)) }
    return wordLooks.first { entry in
        entry.starts.contains { start in
            words.contains { start.hasSuffix("$") ? $0 == start.dropLast() : $0.hasPrefix(start) }
        }
    }?.look
}

extension API.Account {
    var symbol: String {
        switch icon {
        case .landmark: "building.columns"
        case .piggyBank: "dollarsign.bank.building"
        case .creditCard: "creditcard"
        case .handCoins: "arrow.uturn.left.circle"
        case .banknote: "banknote"
        case .trendingUp: "chart.line.uptrend.xyaxis"
        case .wallet: "wallet.bifold"
        case .circleDollarSign: "dollarsign.circle"
        case .briefcase: "briefcase"
        case .house: "house"
        case .car: "car"
        case .shoppingCart: "cart"
        case .graduationCap: "graduationcap"
        case .plane: "airplane"
        case .heart: "heart"
        case .gift: "gift"
        case .coins: "centsign.circle"
        case .bitcoin: "bitcoinsign.circle"
        case .building: "building.2"
        case .store: "storefront"
        }
    }

    /// The colour a User picked, any "#rrggbb".
    var tint: Color {
        guard let value = UInt32(color.dropFirst(), radix: 16) else { return .hueSlateSolid }
        return Color(red: Double(value >> 16 & 255) / 255, green: Double(value >> 8 & 255) / 255, blue: Double(value & 255) / 255)
    }

    var isInvestment: Bool { _type == .investment }
}
