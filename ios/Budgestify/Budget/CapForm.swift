import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Sets the Cap of a category, or removes it.
struct CapForm: View {
    let isNew: Bool
    /// Whether the category has a Cap to remove.
    private let hasCap: Bool
    /// The one the Cap was set in; a new one is in its owner's.
    private let formerCurrency: String?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var householdID: String?
    @State private var categoryID: String?
    @State private var amount: String
    @State private var picksCategory = false
    @State private var asksToRemove = false
    /// The one of the User's other Caps: a tree has a single currency.
    @State private var personalCurrency: String?
    @State private var submitter = Submitter()

    init(householdID: String?, categoryID: String?, cap: Money?) {
        isNew = categoryID == nil
        hasCap = cap != nil
        formerCurrency = cap?.currency
        _householdID = State(initialValue: householdID)
        _categoryID = State(initialValue: categoryID)
        _amount = State(initialValue: cap?.fieldText() ?? "")
    }

    private var currency: String { formerCurrency ?? directory.household(householdID)?.referenceCurrency ?? personalCurrency ?? directory.currency }
    private var typed: Money? { Money(typed: amount, currency: currency).flatMap { $0.minor > 0 ? $0 : nil } }

    var body: some View {
        let homes = directory.homes.filter { directory.isAdmin(of: $0.id) }
        FormSheet(.capFormTitle, canSave: typed != nil && categoryID != nil, typed: [amount], save: save) {
            BareSection {
                VStack(spacing: 0) {
                    AmountField(text: $amount, currency: currency)
                    Text(.capFormEach).font(.subheadline).foregroundStyle(.secondaryInk)
                }
            }
            Section {
                if isNew, !homes.isEmpty {
                    Picker(selection: $householdID) {
                        Text(.capFormMine).tag(String?.none)
                        ForEach(homes, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                    } label: {
                        Text(.capFormWhose)
                    }
                }
                Button {
                    picksCategory = true
                } label: {
                    let category = directory.category(categoryID)
                    HStack {
                        Row(title: Text(category?.fullName ?? String(localized: .txPickCategory))) {
                            IconTile(category?.look ?? .noCategory)
                        } trailing: {
                            EmptyView()
                        }
                        if isNew { Chevron() }
                    }
                }
                .foregroundStyle(.primary)
                .disabled(!isNew)
            }
            .listRowBackground(Color.card)
            if hasCap {
                Section {
                    Button(role: .destructive) {
                        asksToRemove = true
                    } label: {
                        Text(.capFormRemove).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .listRowBackground(Color.card)
                    .confirmationDialog(Text(.capFormRemoveQuestion), isPresented: $asksToRemove, titleVisibility: .visible) {
                        Button(role: .destructive) {
                            remove()
                        } label: {
                            Text(.capFormRemove)
                        }
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .failureAlert(submitter)
        .onChange(of: householdID) { categoryID = nil }
        .task { personalCurrency = try? await connection.client.getCapStatus(query: .init(month: directory.today.monthText)).ok.body.json.currency }
        .sheet(isPresented: $picksCategory) { CategoryPicker(treeID: householdID, isIncome: false, selected: categoryID) { categoryID = $0 }.environment(directory) }
    }

    private func save() async throws {
        guard let typed, let categoryID else { return }
        _ = try await connection.write { try await $0.putCap(path: .init(categoryId: categoryID), body: .json(.init(amount: typed))).ok }
    }

    private func remove() {
        guard let categoryID else { return }
        Task {
            if await submitter.run({ _ = try await connection.write { try await $0.deleteCap(path: .init(categoryId: categoryID)).noContent } }) { dismiss() }
        }
    }
}
