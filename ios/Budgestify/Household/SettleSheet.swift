import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// A payment between two Members, to record.
struct Payment: Hashable, Sendable {
    let householdID: String
    let from: String
    let fromName: String
    let to: String
    let toName: String
    let amount: Money
}

extension Payment {
    init(_ payment: API.SuggestedSettlement, _ balances: API.Balances, _ household: API.Household) {
        self.init(
            householdID: household.id, from: payment.fromMemberId, fromName: balances.name(payment.fromMemberId), to: payment.toMemberId, toName: balances.name(payment.toMemberId),
            amount: payment.amount)
    }
}

/// Records that someone paid back: the app moves no money.
struct SettleSheet: View {
    let payment: Payment
    /// The Household's: the server takes no later date.
    let today: Day
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    @State private var amount: String
    @State private var date: Day
    @State private var transactionID: String?
    /// The payment is recorded, only its Transaction could not be linked.
    @State private var isUnlinked = false
    @State private var lines = Loader<[API.Transaction]>()

    init(payment: Payment, today: Day) {
        self.payment = payment
        self.today = today
        _amount = State(initialValue: payment.amount.fieldText())
        _date = State(initialValue: today)
    }

    private var typed: Money? { Money(typed: amount, currency: payment.amount.currency).flatMap { $0.minor > 0 ? $0 : nil } }

    var body: some View {
        let me = directory.me?.id
        NavigationStack {
            List {
                BareSection {
                    VStack(spacing: 10) {
                        HStack(spacing: 16) {
                            Avatar(payment.fromName, hue: directory.hue(of: payment.from), size: 56)
                            Image(systemName: "chevron.forward").foregroundStyle(.secondaryInk)
                            Avatar(payment.toName, hue: directory.hue(of: payment.to), size: 56)
                        }
                        .accessibilityHidden(true)
                        Text(
                            payment.from == me
                                ? .balancesYouTo(name: payment.toName)
                                : payment.to == me ? .balancesToYou(name: payment.fromName) : .balancesFromTo(name: payment.fromName, other: payment.toName)
                        )
                        .foregroundStyle(.secondaryInk)
                        AmountField(text: $amount, currency: payment.amount.currency)
                    }
                }
                Section {
                    DayPicker(title: .entryDate, day: $date, upTo: today)
                    // the lines of another amount or date prove nothing
                    if lines.key == AnyHashable(wanted), let found = lines.value, !found.isEmpty {
                        Picker(selection: $transactionID) {
                            Text(.settleLater).tag(String?.none)
                            ForEach(found, id: \.id) { Text("\($0.title) · \($0.date.short)").tag(Optional($0.id)) }
                        } label: {
                            Text(.settleLink)
                        }
                    }
                }
                .listRowBackground(Color.card)
                BareSection {
                    VStack(spacing: 14) {
                        Button {
                            Task { if await submitter.run(save) { dismiss() } }
                        } label: {
                            Text(payment.from == me ? .settlePaid : payment.to == me ? .settleReceived : .settleRecord).mainAction(isBusy: submitter.isBusy)
                        }
                        .buttonStyle(.main)
                        .disabled(typed == nil || submitter.isBusy)
                        Text(.settleHint).font(.footnote).foregroundStyle(.secondaryInk).multilineTextAlignment(.center)
                    }
                }
            }
            .appListStyle()
            .screenTitle(.settleTitle)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
        .failureAlert(submitter)
        .alert(Text(.settleUnlinked), isPresented: $isUnlinked) {
            Button(role: .close) { dismiss() }
        } message: {
            Text(.settleUnlinkedMessage)
        }
        .task(id: wanted) {
            transactionID = nil
            guard let typed, payment.from == me || payment.to == me else { return }
            await lines.open(connection.client, key: wanted) { [household = payment.householdID, isPayer = payment.from == me] in
                try await $0.proofs(of: isPayer ? typed.negated : typed, on: date, in: household, me: me)
            }
        }
    }

    private struct Wanted: Hashable {
        let amount: Money?
        let date: Day
    }
    private var wanted: Wanted { Wanted(amount: typed, date: date) }

    private func save() async throws {
        guard let typed else { return }
        let input = API.SettlementInput(fromMemberId: payment.from, toMemberId: payment.to, amount: typed, date: date)
        // a write of its own: the balances know about it even when the link fails
        let id = try await connection.write { [payment] in try await $0.createSettlement(path: .init(householdId: payment.householdID), body: .json(input)).created.body.json.id }
        guard let transactionID else { return }
        do {
            _ = try await connection.write { try await $0.matchSettlement(path: .init(settlementId: id), body: .json(.init(transactionId: transactionID))).ok }
        } catch {
            // recorded: nothing here sends it a second time
            isUnlinked = true
            throw CancellationError()
        }
    }
}

extension Client {
    /// The User's own lines that can show a payment: that very amount on a personal Account, at most five days away.
    fileprivate func proofs(of amount: Money, on date: Day, in household: String, me: String?) async throws -> [API.Transaction] {
        try await listTransactions(query: .init(owner: .me, from: date.adding(days: -5), to: date.adding(days: 5), limit: 200)).ok.body.json.transactions
            .filter { $0.amount == amount && $0.ownerUserId == me && !$0.shared && ($0.householdId == nil || $0.householdId == household) }
    }
}

/// A recorded payment, with what can still be done about it.
struct SettlementActions<Content: View>: View {
    let settlement: API.Settlement
    let rights: SettlementRights
    @ViewBuilder let content: Content
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var submitter = Submitter()
    @State private var asksToCancel = false
    @State private var isLinking = false

    var body: some View {
        VStack(spacing: 12) {
            HStack {
                content
                if hasMore {
                    Menu {
                        buttons
                    } label: {
                        Image(systemName: "ellipsis").frame(width: 44, height: 44).contentShape(.rect)
                    }
                    .foregroundStyle(.secondaryInk)
                    .accessibilityLabel(Text(.actionMore))
                }
            }
            if rights.canConfirm(settlement) { Button(action: confirm) { Text(.settlementsConfirm) }.buttonStyle(.soft) }
        }
        .swipeActions(allowsFullSwipe: false) { buttons }
        .contextMenu { buttons }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .confirmationDialog(Text(settlement.status == .confirmed ? .settleReopenQuestion : .settleCancelQuestion), isPresented: $asksToCancel, titleVisibility: .visible) {
            Button(role: .destructive) {
                run { [settlement] in _ = try await $0.cancelSettlement(path: .init(settlementId: settlement.id)).ok }
            } label: {
                Text(settlement.status == .confirmed ? .settlementsReopen : .settleCancel)
            }
        } message: {
            Text(.settleCancelMessage)
        }
        .sheet(isPresented: $isLinking) { LinkPaymentView(settlement: settlement).environment(directory) }
    }

    /// Something else than confirming it, which has its own button.
    private var hasMore: Bool {
        rights.canLink(settlement) || (rights.link(of: settlement) != nil && settlement.status != .cancelled) || rights.canCancel(settlement) || rights.canReopen(settlement)
    }

    private func confirm() { run { [settlement] in _ = try await $0.confirmSettlement(path: .init(settlementId: settlement.id)).ok } }

    @ViewBuilder private var buttons: some View {
        if rights.canConfirm(settlement) { button(.settleConfirm, "checkmark", confirm).tint(.accent) }
        if rights.canLink(settlement) {
            button(.settleLink, "link") { isLinking = true }.tint(.hueBlueSolid)
        } else if rights.link(of: settlement) != nil, settlement.status != .cancelled {
            button(.settlementsUnlink, "personalhotspot.slash") {
                run { [settlement] in _ = try await $0.unlinkSettlementTransaction(path: .init(settlementId: settlement.id)).noContent }
            }
            .tint(.hueBlueSolid)
        }
        if rights.canCancel(settlement) {
            button(.settleCancel, "xmark", role: .destructive) { asksToCancel = true }.tint(.danger)
        } else if rights.canReopen(settlement) {
            button(.settlementsReopen, "arrow.uturn.backward", role: .destructive) { asksToCancel = true }.tint(.danger)
        }
    }

    private func button(_ title: LocalizedStringResource, _ symbol: String, role: ButtonRole? = nil, _ action: @escaping () -> Void) -> some View {
        Button(role: role, action: action) {
            Label {
                Text(title)
            } icon: {
                Image(systemName: symbol)
            }
        }
    }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}

/// Chooses the User's own line that shows a payment: it stops counting as income or spending.
private struct LinkPaymentView: View {
    let settlement: API.Settlement
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var loader = Loader<[API.Transaction]>()
    @State private var submitter = Submitter()

    var body: some View {
        let me = directory.me?.id
        NavigationStack {
            AppList(loader) { [settlement] in
                try await $0.proofs(of: settlement.fromMemberId == me ? settlement.amount.negated : settlement.amount, on: settlement.date, in: settlement.householdId, me: me)
            } content: { lines in
                if !lines.isEmpty {
                    Section {
                        ForEach(lines, id: \.id) { line in
                            Button {
                                link(line)
                            } label: {
                                TransactionRow(transaction: line, subtitle: .date)
                            }.foregroundStyle(.primary)
                        }
                    } footer: {
                        Text(.settlementsMatchPick)
                    }
                    .listRowBackground(Color.card)
                }
            }
            .overlay { if loader.value?.isEmpty == true { MessageState(look: Look("link", .slate), title: .settleNoLine, message: .settlementsMatchNone) } }
            .disabled(submitter.isBusy)
            .failureAlert(submitter)
            .screenTitle(.settleLink)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .presentationDetents([.medium, .large])
    }

    private func link(_ line: API.Transaction) {
        Task {
            let isLinked = await submitter.run {
                _ = try await connection.write { [settlement] in
                    try await $0.matchSettlement(path: .init(settlementId: settlement.id), body: .json(.init(transactionId: line.id))).ok
                }
            }
            if isLinked { dismiss() }
        }
    }
}
