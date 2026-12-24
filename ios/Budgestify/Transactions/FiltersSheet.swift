import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// Narrows the list of Transactions.
struct FiltersSheet: View {
    enum Period: Hashable { case any, thisMonth, threeMonths, year, dates }

    @Binding var filter: TransactionFilter
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var draft: TransactionFilter
    @State private var period: Period
    @State private var tags = Loader<[String]>()
    @State private var picksCategory = false

    init(filter: Binding<TransactionFilter>, today: Day) {
        _filter = filter
        _draft = State(initialValue: filter.wrappedValue)
        let from = filter.wrappedValue.from
        _period = State(
            initialValue: from == nil && filter.wrappedValue.to == nil
                ? .any
                : from == today.firstOfMonth && filter.wrappedValue.to == nil
                    ? .thisMonth
                    : from == today.adding(months: -3) && filter.wrappedValue.to == nil
                        ? .threeMonths : from == today.adding(months: -12) && filter.wrappedValue.to == nil ? .year : .dates)
    }

    var body: some View {
        let today = directory.today
        FormSheet(.filtersTitle, canSave: (draft.from ?? .distantPast) <= (draft.to ?? .distantFuture)) {
            filter = draft
        } content: {
            Section {
                Picker(selection: $period) {
                    Text(.filtersAny).tag(Period.any)
                    Text(.filtersThisMonth).tag(Period.thisMonth)
                    Text(.filtersThreeMonths).tag(Period.threeMonths)
                    Text(.filtersYear).tag(Period.year)
                    Text(.filtersDates).tag(Period.dates)
                } label: {
                    Text(.filtersPeriod)
                }
                if period == .dates {
                    DayPicker(
                        title: .filtersFrom,
                        day: Binding {
                            draft.from ?? today.firstOfMonth
                        } set: {
                            draft.from = $0
                        })
                    DayPicker(
                        title: .filtersTo,
                        day: Binding {
                            draft.to ?? today
                        } set: {
                            draft.to = $0
                        })
                }
            }
            .listRowBackground(Color.card)
            Section {
                Picker(selection: $draft.accountID) {
                    Text(.filtersAllAccounts).tag(String?.none)
                    ForEach(directory.accounts.filter { !$0.archived }, id: \.id) { Text($0.name).tag(Optional($0.id)) }
                } label: {
                    Text(.entryAccount)
                }
                Button {
                    picksCategory = true
                } label: {
                    FieldRow(title: .entryCategory, value: directory.category(draft.categoryID)?.name ?? String(localized: .filtersAllCategories))
                }
                .foregroundStyle(.primary)
                Picker(selection: $draft.tag) {
                    Text(.filtersNoTag).tag(String?.none)
                    ForEach(tags.value ?? [draft.tag].compactMap(\.self), id: \.self) { Text(verbatim: "#\($0)").tag(Optional($0)) }
                } label: {
                    Text(.filtersTag)
                }
            } header: {
                GroupTitle(title: String(localized: .filtersAccountAndCategory))
            }
            .listRowBackground(Color.card)
            Section {
                Toggle(isOn: $draft.isUncategorised) { Text(.filtersUncategorised) }
                Toggle(isOn: $draft.isShared) { Text(.filtersShared) }
            } header: {
                GroupTitle(title: String(localized: .filtersOnly))
            }
            .listRowBackground(Color.card)
            Section {
                Button {
                    filter = TransactionFilter(search: filter.search)
                    dismiss()
                } label: {
                    Text(.filtersClear).fontWeight(.semibold).frame(maxWidth: .infinity)
                }
                .listRowBackground(Color.card)
            }
        }
        .onChange(of: period) {
            draft.to = nil
            switch period {
            case .any: draft.from = nil
            case .thisMonth: draft.from = today.firstOfMonth
            case .threeMonths: draft.from = today.adding(months: -3)
            case .year: draft.from = today.adding(months: -12)
            case .dates: (draft.from, draft.to) = (draft.from ?? today.firstOfMonth, today)
            }
        }
        .task {
            await tags.load(connection.client) { try await $0.listTags().ok.body.json }
        }
        .sheet(isPresented: $picksCategory) {
            CategoryPicker(treeID: directory.account(draft.accountID)?.householdId, isIncome: draft.kind == .income, canRemove: draft.categoryID != nil) { draft.categoryID = $0 }
                .environment(directory)
        }
    }
}

extension Day {
    static let distantPast = Day("1900-01-01")!
    static let distantFuture = Day("2200-12-31")!
}
