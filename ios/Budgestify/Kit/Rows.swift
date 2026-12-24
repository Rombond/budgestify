import BudgestifyValues
import SwiftUI

/// The smaller tile of settings and accounts: a white symbol on a solid colour.
struct SolidTile: View {
    let symbol: String
    let color: Color
    @ScaledMetric(relativeTo: .body) private var size = 30.0

    init(_ symbol: String, _ color: Color) {
        self.symbol = symbol
        self.color = color
    }

    var body: some View {
        RoundedRectangle(cornerRadius: size * 0.28)
            .fill(color)
            .frame(width: size, height: size)
            .overlay { Image(systemName: symbol).font(.system(size: size * 0.48, weight: .medium)).foregroundStyle(.white) }
            .accessibilityHidden(true)
    }
}

/// Icon, title and subtitle, and what is at the end. At accessibility sizes they are one under the other.
struct Row<Icon: View, Trailing: View>: View {
    let title: Text
    var subtitle: Text?
    @ViewBuilder var icon: Icon
    @ViewBuilder var trailing: Trailing
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let isLarge = typeSize.isAccessibilitySize
        let outer = isLarge ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8)) : AnyLayout(HStackLayout(spacing: 12))
        let inner = isLarge ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(spacing: 8))
        outer {
            icon
            inner {
                VStack(alignment: .leading, spacing: 2) {
                    title.font(.body.weight(.medium)).lineLimit(isLarge ? nil : 2)
                    if let subtitle {
                        subtitle.font(.footnote).foregroundStyle(.secondaryInk).lineLimit(isLarge ? nil : 2)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                VStack(alignment: isLarge ? .leading : .trailing, spacing: 2) { trailing }.layoutPriority(1)
            }
        }
        .padding(.vertical, 2)
        .contentShape(.rect)
        .accessibilityElement(children: .combine)
    }
}

extension Row where Icon == IconTile, Trailing == AmountText {
    /// A movement of a category.
    init(_ look: Look, _ title: String, _ subtitle: String?, movement: Money) {
        self.init(title: Text(title), subtitle: subtitle.map { Text($0) }) {
            IconTile(look)
        } trailing: {
            AmountText(movement: movement)
        }
    }
}

/// The title of a section of cards, with at most one action.
struct SectionTitle<Action: View>: View {
    let title: LocalizedStringResource
    @ViewBuilder var action: Action
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline))
        layout {
            Text(title).font(.title3.bold()).foregroundStyle(.ink).frame(maxWidth: .infinity, alignment: .leading).accessibilityAddTraits(.isHeader)
            // several titles have the same button: VoiceOver says which one it is
            action.font(.body).buttonStyle(.borderless).foregroundStyle(.accent).frame(minHeight: 44).contentShape(.rect).about(Text(title))
        }
        .textCase(nil)
        .listRowInsets(.horizontal, 4)
    }
}

extension SectionTitle where Action == EmptyView {
    init(_ title: LocalizedStringResource) { self.init(title: title) { EmptyView() } }
}

/// The quieter title of a group of rows ("Cette semaine"), with a figure at its end.
struct GroupTitle: View {
    let title: String
    var amount: Money?
    @Environment(\.amounts) private var amounts
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout())
        layout {
            Text(title).frame(maxWidth: .infinity, alignment: .leading)
            if let amount { Text(amounts(amount)).fontWeight(.regular) }
        }
        .font(.subheadline.weight(.semibold))
        .foregroundStyle(.secondaryInk)
        .textCase(nil)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// A person: the first letter of their name on their hue.
struct Avatar: View {
    let name: String
    let hue: Hue
    @ScaledMetric private var size: CGFloat

    init(_ name: String, hue: Hue, size: CGFloat = 40) {
        self.name = name
        self.hue = hue
        _size = ScaledMetric(wrappedValue: size, relativeTo: .body)
    }

    var body: some View {
        Circle()
            .fill(hue.soft)
            .frame(width: size, height: size)
            .overlay {
                Text(name.prefix(1).localizedUppercase).font(.system(size: size * 0.4, weight: .semibold)).foregroundStyle(hue.ink)
            }
            .accessibilityHidden(true)
    }
}

/// The wide quiet button at the end of a screen ("Modifier le plafond").
struct SoftButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body.weight(.semibold))
            .foregroundStyle(.onSoftTint)
            .frame(maxWidth: .infinity, minHeight: 50)
            .background(.softTint, in: .capsule)
            .opacity(configuration.isPressed ? 0.6 : 1)
            .contentShape(.capsule)
    }
}

extension ButtonStyle where Self == SoftButtonStyle {
    static var soft: SoftButtonStyle { SoftButtonStyle() }
}

/// Side by side; one under the other at accessibility sizes, where a line has no room for two things.
struct Reflow<Content: View>: View {
    var spacing: Double = 8
    @ViewBuilder let content: Content
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: spacing)) : AnyLayout(HStackLayout(spacing: spacing))
        layout { content }
    }
}

/// What else can be done with a row, in sight: a swipe or a long press has to be guessed.
struct MoreMenu<Items: View>: View {
    /// What it acts on, for VoiceOver.
    let subject: String
    @ViewBuilder let items: Items

    var body: some View {
        Menu {
            items
        } label: {
            Image(systemName: "ellipsis").frame(width: 44, height: 44).contentShape(.rect)
        }
        .buttonStyle(.borderless)
        .foregroundStyle(.secondaryInk)
        .accessibilityLabel(Text(.actionMore))
        .about(Text(subject))
    }
}

extension View {
    /// Adds to the name VoiceOver reads what a button acts on, when others have the same name.
    func about(_ subject: Text) -> some View {
        accessibilityLabel { label in
            label
            subject
        }
    }
}

/// Content on the background of a list, above its cards.
struct BareSection<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        Section {
        } header: {
            content
                .textCase(nil)
                .font(.body)
                .foregroundStyle(.ink)
                .frame(maxWidth: .infinity, alignment: .leading)
                .listRowInsets(.init(top: 0, leading: 4, bottom: 0, trailing: 4))
        }
    }
}

extension Color {
    /// The background of a card, marked when the second column shows what it opens.
    static func openCard(_ isOpen: Bool) -> some View { Color.card.overlay(.accent.opacity(isOpen ? 0.12 : 0)) }
}
