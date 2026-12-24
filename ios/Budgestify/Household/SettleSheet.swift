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
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    @State private var amount: String
    @State private var date: Day
    @State private var transactionID: String?
    @State private var lines = Loader<[API.Transaction]>()

    init(payment: Payment, today: Day) {
        self.payment = payment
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
                    DayPicker(title: .entryDate, day: $date, upTo: directory.today)
                    if let found = lines.value, !found.isEmpty {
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
        .task(id: typed) {
            guard let typed, payment.from == me || payment.to == me else { return }
            // the User's own lines of that amount, lately
            let mine = Set(directory.accounts.filter { $0.ownerUserId == me }.map(\.id))
            let wanted = payment.from == me ? typed.negated : typed
            await lines.load(connection.client) { [today = directory.today] in
                try await $0.listTransactions(query: .init(owner: .me, from: today.adding(days: -30), limit: 200)).ok.body.json.transactions
                    .filter { $0.amount == wanted && mine.contains($0.accountId) && !$0.shared }
            }
        }
    }

    private func save() async throws {
        guard let typed else { return }
        let input = API.SettlementInput(fromMemberId: payment.from, toMemberId: payment.to, amount: typed, date: date, transactionId: transactionID)
        _ = try await connection.write { [payment] in try await $0.createSettlement(path: .init(householdId: payment.householdID), body: .json(input)).created }
    }
}

/// A recorded payment, that can be confirmed or cancelled.
struct SettlementActions<Content: View>: View {
    let settlement: API.Settlement
    @ViewBuilder let content: Content
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var submitter = Submitter()
    @State private var asksToCancel = false

    var body: some View {
        if settlement.status == .cancelled {
            content
        } else {
            content
                .swipeActions(allowsFullSwipe: false) { buttons }
                .contextMenu { buttons }
                .disabled(submitter.isBusy)
                .failureAlert(submitter)
                .confirmationDialog(Text(.settleCancelQuestion), isPresented: $asksToCancel, titleVisibility: .visible) {
                    Button(role: .destructive) {
                        run { [settlement] in _ = try await $0.cancelSettlement(path: .init(settlementId: settlement.id)).ok }
                    } label: {
                        Text(.settleCancel)
                    }
                } message: {
                    Text(.settleCancelMessage)
                }
        }
    }

    @ViewBuilder private var buttons: some View {
        // only the one who receives can say the money arrived
        if settlement.status == .paid, settlement.toMemberId == directory.me?.id {
            Button {
                run { [settlement] in _ = try await $0.confirmSettlement(path: .init(settlementId: settlement.id)).ok }
            } label: {
                Label {
                    Text(.settleConfirm)
                } icon: {
                    Image(systemName: "checkmark")
                }
            }
            .tint(.accent)
        }
        Button(role: .destructive) {
            asksToCancel = true
        } label: {
            Label {
                Text(.settleCancel)
            } icon: {
                Image(systemName: "xmark")
            }
        }.tint(.danger)
    }

    private func run(_ call: @escaping (Client) async throws -> Void) {
        Task { await submitter.run { try await connection.write(call) } }
    }
}
