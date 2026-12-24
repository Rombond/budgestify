import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// One Cap: what is left, the last months, and what was spent in it.
struct CapView: View {
    struct Content: Sendable {
        /// The last six months, oldest first; nil when the category had no Cap then.
        let months: [(month: Day, status: API.CapStatus?)]
        let transactions: [API.Transaction]
        /// The list stops before the end of the month.
        let hasMore: Bool
    }

    let categoryID: String
    /// Today's when nil.
    let month: Day?
    @Environment(Directory.self) private var directory
    @Environment(Router.self) private var router
    @Environment(\.amounts) private var amounts
    @Environment(\.place) private var place
    @State private var loader = Loader<Content>()
    @State private var showsHistory = false

    var body: some View {
        let shown = month ?? directory.today
        let category = directory.category(categoryID)
        AppList(loader, key: shown.firstOfMonth) { [categoryID] client in
            async let transactions = client.listTransactions(
                query: .init(
                    householdId: category?.householdID, categoryId: categoryID, owner: category?.householdID == nil ? .me : .shared, from: shown.firstOfMonth,
                    to: shown.lastOfMonth, limit: 50)
            ).ok.body.json
            var months: [(Day, API.CapStatus?)] = []
            try await withThrowingTaskGroup(of: (Day, API.CapStatus?).self) { group in
                for back in 0..<6 {
                    let month = shown.firstOfMonth.adding(months: -back)
                    group.addTask {
                        let report = try await client.getCapStatus(query: .init(householdId: category?.householdID, month: month.monthText)).ok.body.json
                        return (month, report.statuses.first { $0.categoryId == categoryID })
                    }
                }
                for try await month in group { months.append(month) }
            }
            let page = try await transactions
            return Content(
                months: months.sorted { $0.0 < $1.0 }.map { (month: $0.0, status: $0.1) }, transactions: page.transactions, hasMore: page.nextCursor?.isEmpty == false)
        } content: { content in
            let status = content.months.last?.status
            BareSection {
                VStack(spacing: 8) {
                    IconTile(category?.look ?? .noCategory, size: 72)
                    if let status {
                        Text(status.left(amounts)).font(.title.bold()).monospacedDigit().minimumScaleFactor(0.6)
                            .foregroundStyle(status.over ? AnyShapeStyle(.danger) : AnyShapeStyle(.ink))
                        Text(.capSpentIn(spent: amounts(status.spent), cap: amounts(status.cap), month: shown.formatted(.dateTime.month(.wide))))
                            .font(.subheadline).foregroundStyle(.secondaryInk)
                        UsageBar(ratio: status.spent.ratio(to: status.cap), color: status.over ? .danger : category?.look.hue.solid ?? .accent, height: 14)
                            .padding(.top, 8)
                    } else {
                        Text(.budgetCapsNone).font(.title2.bold())
                    }
                }
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .accessibilityElement(children: .combine)
            }
            if let currency = status?.cap.currency {
                Section {
                    VStack(alignment: .leading, spacing: 12) {
                        Text(.capSixMonths).font(.headline).accessibilityAddTraits(.isHeader)
                        MonthBars(
                            bars: content.months.map { .init(month: $0.month, amount: $0.status?.spent ?? Money(minor: 0, currency: currency)) },
                            color: category?.look.hue.solid ?? .accent)
                    }
                    .padding(.vertical, 6)
                    .listRowBackground(Color.card)
                }
            }
            Section {
                if content.transactions.isEmpty { Text(.capNothing).foregroundStyle(.secondaryInk) }
                ForEach(content.transactions, id: \.id) { transaction in
                    RouteLink(.transaction(id: transaction.id), hasChevron: false) { TransactionRow(transaction: transaction, subtitle: .date) }
                }
            } header: {
                SectionTitle(title: .capInside) {
                    if content.hasMore {
                        SeeAll {
                            let household = category?.householdID
                            let filter = TransactionFilter(
                                categoryID: categoryID, householdID: household, from: shown.firstOfMonth, to: shown.lastOfMonth, isShared: household != nil,
                                isMine: household == nil)
                            router.open(.transactions(filter), from: place)
                        }
                    }
                }
            }
            .listRowBackground(Color.card)
            if status != nil {
                Section {
                    Button {
                        showsHistory = true
                    } label: {
                        FieldRow(title: .detailHistory, value: "")
                    }.foregroundStyle(.primary)
                }
                .listRowBackground(Color.card)
            }
        }
        .sheet(isPresented: $showsHistory) {
            HistoryView { [categoryID] in try await $0.getCapHistory(path: .init(categoryId: categoryID)).ok.body.json }.environment(directory)
        }
        .navigationTitle(category?.name ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if directory.canSetCaps(in: category?.householdID) {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        router.sheet = .cap(householdID: category?.householdID, categoryID: categoryID, amount: loader.value?.months.last?.status?.cap)
                    } label: {
                        Label {
                            Text(.capEdit)
                        } icon: {
                            Image(systemName: "pencil")
                        }
                    }
                    .disabled(loader.value == nil)
                }
            }
        }
    }
}
