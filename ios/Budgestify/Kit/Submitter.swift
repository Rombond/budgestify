import BudgestifyCore
import SwiftUI

/// Something being saved: one at a time, and what the server said when it refused.
@Observable
final class Submitter {
    private(set) var isBusy = false
    var failure: Failure?

    /// True when it was saved.
    @discardableResult func run(_ action: () async throws -> Void) async -> Bool {
        guard !isBusy else { return false }
        isBusy = true
        defer { isBusy = false }
        do {
            try await Failure.unwrapping { try await action() }
            return true
        } catch let error as Failure {
            failure = error
        } catch {}
        return false
    }
}

extension View {
    /// Says why something was not saved.
    func failureAlert(_ submitter: Submitter) -> some View {
        alert(
            Text(.formFailed),
            isPresented: Binding {
                submitter.failure != nil
            } set: {
                if !$0 { submitter.failure = nil }
            }, presenting: submitter.failure,
            actions: { _ in
                Button(role: .confirm) {
                } label: {
                    Text(.actionDone)
                }
            }, message: { Text($0.message) })
    }
}

/// A sheet that fills something in: a cross on the left, the check mark on the right.
struct FormSheet<Content: View>: View {
    let title: LocalizedStringResource
    let canSave: Bool
    /// What was typed: closing the sheet asks first once it has changed.
    let typed: [String]
    let save: () async throws -> Void
    @ViewBuilder let content: Content
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    /// What the texts were before the person changed them.
    @State private var original: [String]?
    @State private var isFilled = false

    init(_ title: LocalizedStringResource, canSave: Bool, typed: [String] = [], save: @escaping () async throws -> Void, @ViewBuilder content: () -> Content) {
        self.title = title
        self.canSave = canSave
        self.typed = typed
        self.save = save
        self.content = content()
    }

    var body: some View {
        let hasChanged = original != nil && original != typed
        NavigationStack {
            List { content }
                .appListStyle()
                .scrollDismissesKeyboard(.interactively)
                .screenTitle(title)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        FormCloseButton(hasChanged: hasChanged)
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        SaveButton(isBusy: submitter.isBusy) { Task { if await submitter.run(save) { dismiss() } } }
                            .disabled(!canSave || submitter.isBusy)
                    }
                }
        }
        .failureAlert(submitter)
        .interactiveDismissDisabled(submitter.isBusy || hasChanged)
        .holdsTyping()
        .onChange(of: typed) { before, _ in if isFilled, original == nil { original = before } }
        .task {
            // a form fills itself in as it appears: only what comes after is typed
            try? await Task.sleep(for: .milliseconds(200))
            isFilled = true
        }
    }
}

/// The check mark that saves a sheet; it turns while the server answers.
struct SaveButton: View {
    let isBusy: Bool
    let action: () -> Void

    /// The green of the light mode in both: the system always draws a white check mark, too pale on the light green of the dark mode.
    private static let green = Color(UIColor(Color.accent).resolvedColor(with: UITraitCollection(userInterfaceStyle: .light)))

    var body: some View {
        Button(role: .confirm, action: action) {
            if isBusy {
                ProgressView().accessibilityLabel(Text(.actionSave))
            } else {
                Label {
                    Text(.actionSave)
                } icon: {
                    Image(systemName: "checkmark")
                }
            }
        }
        .tint(Self.green)
        .keyboardShortcut(.return, modifiers: .command)
    }
}

struct CloseButton: View {
    /// Closes the sheet when nil.
    var action: (() -> Void)?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Button(role: .close) {
            if let action { action() } else { dismiss() }
        } label: {
            Label {
                Text(.actionClose)
            } icon: {
                Image(systemName: "xmark")
            }
        }
        .keyboardShortcut(.cancelAction)
    }
}

/// Closes a form, after a question once something was typed.
struct FormCloseButton: View {
    let hasChanged: Bool
    @Environment(\.dismiss) private var dismiss
    @State private var asksToDiscard = false

    var body: some View {
        CloseButton { if hasChanged { asksToDiscard = true } else { dismiss() } }
            .confirmationDialog(Text(.formDiscardQuestion), isPresented: $asksToDiscard, titleVisibility: .visible) {
                Button(role: .destructive) {
                    dismiss()
                } label: {
                    Text(.formDiscard)
                }
            }
    }
}

/// The amount being typed, in large in the middle of the sheet.
struct AmountField: View {
    @Binding var text: String
    let currency: String
    var label: LocalizedStringResource = .entryAmount
    @Environment(\.locale) private var locale
    @FocusState private var isFocused: Bool

    var body: some View {
        let symbol = Text(locale.symbol(of: currency)).font(.title.bold()).foregroundStyle(.secondaryInk)
        let leads = locale.writesSymbolFirst(currency)
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            if leads { symbol }
            TextField(text: $text, prompt: Text(verbatim: "0")) { Text(label) }.accessibilityLabel(Text(label))
                .keyboardType(.decimalPad)
                .multilineTextAlignment(.center)
                .font(.system(.largeTitle, weight: .bold))
                .fixedSize()
                .focused($isFocused)
                .accessibilityLabel(Text(label))
            if !leads { symbol }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 4)
        .contentShape(.rect)
        .onTapGesture { isFocused = true }
    }
}

extension Locale {
    func symbol(of currency: String) -> String {
        var components = Locale.Components(locale: self)
        components.currency = Locale.Currency(currency)
        return Locale(components: components).currencySymbol ?? currency
    }

    /// "$5" in English, "5 $" in French.
    func writesSymbolFirst(_ currency: String) -> Bool { 0.formatted(.currency(code: currency).locale(self)).first?.isNumber == false }
}

extension Binding {
    /// True for the item a question is about: the row it was asked from shows it, not the whole screen.
    func isSet<Item: Equatable & Sendable>(to item: Item) -> Binding<Bool> where Value == Item? {
        Binding<Bool> {
            wrappedValue == item
        } set: {
            if !$0 { wrappedValue = nil }
        }
    }
}
