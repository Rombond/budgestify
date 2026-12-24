import BudgestifyAPI
import BudgestifyCore

/// What the User may do about a payment, as in the web app. The server decides: this only hides what it would refuse.
struct SettlementRights: Hashable, Sendable {
    enum Suggestion { case pay, forgive }

    let me: String?
    let isAdmin: Bool
    /// The Guests and those who left: an admin acts for them. The others act for themselves.
    let represented: Set<String>
    let present: Set<String>

    init(_ household: API.Household, _ balances: API.Balances, _ directory: Directory) {
        me = directory.me?.id
        isAdmin = directory.isAdmin(of: household.id)
        represented = Set(balances.members.filter { $0.guest || $0.former }.map(\.memberId))
        present = Set(balances.members.map(\.memberId))
    }

    /// An admin never acts for the other side of their own payment.
    private func actsFor(_ party: String, facing other: String) -> Bool {
        party == me || (isAdmin && other != me && (represented.contains(party) || !present.contains(party)))
    }

    /// The one who owes notes the payment; the one who is owed may say it is settled.
    func action(on payment: API.SuggestedSettlement) -> Suggestion? { action(from: payment.fromMemberId, to: payment.toMemberId) }

    func action(from: String, to: String) -> Suggestion? {
        if from == me { return .pay }
        if to == me { return .forgive }
        return actsFor(from, facing: to) ? .pay : nil
    }

    func canConfirm(_ payment: API.Settlement) -> Bool { payment.status == .paid && actsFor(payment.toMemberId, facing: payment.fromMemberId) }
    /// Once confirmed, only the one who was paid can take it back.
    func canReopen(_ payment: API.Settlement) -> Bool { payment.status == .confirmed && actsFor(payment.toMemberId, facing: payment.fromMemberId) }
    func canCancel(_ payment: API.Settlement) -> Bool {
        payment.status == .paid && (actsFor(payment.toMemberId, facing: payment.fromMemberId) || actsFor(payment.fromMemberId, facing: payment.toMemberId))
    }

    /// The User's own line that shows the payment, on their side.
    func link(of payment: API.Settlement) -> String? {
        payment.fromMemberId == me ? payment.paidTransactionId : payment.toMemberId == me ? payment.transactionId : nil
    }
    func canLink(_ payment: API.Settlement) -> Bool {
        payment.status != .cancelled && (payment.fromMemberId == me || payment.toMemberId == me) && link(of: payment) == nil
    }
}
