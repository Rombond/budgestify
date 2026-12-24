import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What was just filed or shared all at once, and what could be filed like the last one.
/// Asked and told over any screen: the row it came from may be gone from its list.
@Observable
final class Runs {
    /// Uncategorised lines of the Merchant of a line that was just filed.
    struct Similar {
        let line: API.Transaction
        let count: Int
        let isMore: Bool

        var question: LocalizedStringResource { isMore ? .txSimilarQuestionMore(count: count.formatted()) : .txSimilarQuestion(count: count) }
    }

    enum Kind {
        case categories
        /// Nil: private again.
        case sharing(with: String?)
    }

    struct Outcome {
        let title: LocalizedStringResource
        var details: [LocalizedStringResource] = []
        /// What can be undone.
        var runID: String?
        /// Undoing does not remove them.
        var madeRules = false
    }

    var similar: Similar?
    var outcome: Outcome?
    let submitter = Submitter()

    /// After a new category: are there others of the same Merchant without one?
    func offerSimilar(to line: API.Transaction, before: String?, on connection: Connection) async {
        guard line.categoryId != nil, line.categoryId != before, let merchant = line.merchantKey else { return }
        let page = try? await connection.client.listTransactions(
            query: .init(householdId: line.householdId, merchantKey: merchant, sign: line.amount.isNegative ? .out : ._in, uncategorised: true, limit: 200)
        ).ok.body.json
        guard let page else { return }
        // without a Household the server lists every line, those of the others too
        let count = page.transactions.count { $0.id != line.id && $0.householdId == line.householdId }
        guard count > 0 else { return }
        // the sheet the category was chosen in goes away first
        try? await Task.sleep(for: .milliseconds(500))
        similar = Similar(line: line, count: count, isMore: page.nextCursor != nil)
    }

    func applyToSimilar(_ similar: Similar, always: Bool, on connection: Connection) async {
        let line = similar.line
        guard let merchant = line.merchantKey, let category = line.categoryId else { return }
        await start(
            .init(
                mode: .groups, householdId: line.householdId,
                groups: [.init(merchantKey: merchant, sign: line.amount.isNegative ? .out : ._in, categoryId: category, createRule: always)]), on: connection)
    }

    @discardableResult func start(_ input: API.CategorisationRunInput, _ kind: Kind = .categories, on connection: Connection) async -> Bool {
        await submitter.run {
            let result = try await connection.write { try await $0.createCategorisationRun(body: .json(input)).ok.body.json }
            outcome = Outcome(result, kind)
        }
    }

    /// The charge and its rule are there, but its past Due items are left to match by hand.
    func tell(_ accepted: API.AcceptChargeSuggestionResult) async {
        guard accepted.matchFailed == true else { return }
        try? await Task.sleep(for: .milliseconds(500))
        outcome = Outcome(title: .recurringSuggestedAcceptedMatchFailed)
    }

    func undo(_ runID: String, madeRules: Bool = false, on connection: Connection) async {
        await submitter.run {
            let undone = try await connection.write { try await $0.undoCategorisationRun(path: .init(runId: runID)).ok.body.json }
            outcome = Outcome(
                title: undone.keptChanged > 0 ? .reviewUndoneKept(reverted: undone.reverted, kept: undone.keptChanged) : .reviewUndoneCount(count: undone.reverted),
                details: madeRules ? [.reviewUndoRuleStays] : [])
        }
    }
}

extension Runs.Outcome {
    init(_ result: API.CategorisationRunResult, _ kind: Runs.Kind) {
        let count = result.categorised
        runID = result.runId
        switch kind {
        case _ where count == 0: title = .runsUnchanged
        case .categories: title = .rulesApplied(count: count)
        case .sharing(let household?): title = .sharingDoneWith(count: count, household: household)
        case .sharing(nil): title = .sharingDonePrivate(count: count)
        }
        if result.skipped > 0 {
            if case .sharing = kind { details.append(.sharingSkipped(skipped: result.skipped.formatted())) } else { details.append(.runsSkipped(count: result.skipped)) }
        }
        if let rules = result.rulesCreated, rules > 0 {
            madeRules = true
            details.append(.reviewRuleCreated(count: rules))
        }
        if (result.rulesFailed ?? 0) > 0 { details.append(.reviewRuleFailed) }
        if result.truncated == true { details.append(.reviewTruncated) }
    }
}

/// Shows the questions and the results of `Runs`.
struct RunAlerts: ViewModifier {
    @Bindable var runs: Runs
    @Environment(Connection.self) private var connection

    func body(content: Content) -> some View {
        content
            .alert(
                runs.similar?.question ?? .txSimilarApply,
                item: $runs.similar
            ) { similar in
                Button {
                    Task { await runs.applyToSimilar(similar, always: false, on: connection) }
                } label: {
                    Text(.txSimilarApply)
                }
                Button {
                    Task { await runs.applyToSimilar(similar, always: true, on: connection) }
                } label: {
                    Text(.txSimilarAlways)
                }
                Button(role: .cancel) {
                } label: {
                    Text(.txSimilarNo)
                }
            } message: {
                Text(.txSimilarMessage(merchant: $0.line.merchant ?? $0.line.description))
            }
            .alert(runs.outcome?.title ?? .runsUnchanged, item: $runs.outcome) { outcome in
                if let id = outcome.runID {
                    Button {
                        Task { await runs.undo(id, madeRules: outcome.madeRules, on: connection) }
                    } label: {
                        Text(.runsPutBack)
                    }
                }
                Button(role: .close) {
                } label: {
                    Text(.actionClose)
                }
            } message: {
                if !$0.details.isEmpty { Text($0.details.map { String(localized: $0) }.joined(separator: " ")) }
            }
            .failureAlert(runs.submitter)
    }
}

/// The last times lines were filed or shared all at once, each of which can be undone.
struct RunsSheet: View {
    @Environment(Connection.self) private var connection
    @State private var loader = Loader<[API.CategorisationRun]>()
    @State private var runs = Runs()

    var body: some View {
        NavigationStack {
            AppList(loader) {
                try await $0.listCategorisationRuns().ok.body.json
            } content: { all in
                if all.isEmpty {
                    BareSection { MessageState(look: Look("clock.arrow.circlepath", .slate), title: .reviewRunsEmpty, message: .reviewRunsHint) }
                } else {
                    Section {
                        ForEach(all, id: \.id) { row($0) }
                    } footer: {
                        Text(.reviewRunsHint)
                    }
                    .listRowBackground(Color.card)
                }
            }
            .disabled(runs.submitter.isBusy)
            .screenTitle(.reviewRunsTitle)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton() } }
        }
        .modifier(RunAlerts(runs: runs))
    }

    private func row(_ run: API.CategorisationRun) -> some View {
        Reflow {
            VStack(alignment: .leading, spacing: 2) {
                Text(run.title)
                Text(
                    ([
                        String(localized: .reviewLines(count: run.kind == .matchPast ? run.settled : run.categorised)),
                        run.createdAt.formatted(date: .abbreviated, time: .shortened),
                    ]
                        + (run.undoneAt == nil ? [] : [String(localized: .reviewRunsUndone)])).joined(separator: " · ")
                )
                .font(.footnote).foregroundStyle(.secondaryInk)
            }
            .accessibilityElement(children: .combine)
            Spacer(minLength: 0)
            if run.undoneAt == nil {
                Button {
                    Task { await runs.undo(run.id, on: connection) }
                } label: {
                    Text(.actionUndo).frame(minHeight: 44)
                }
                .buttonStyle(.borderless)
                .about(Text(run.title))
            }
        }
    }
}

extension API.CategorisationRun {
    fileprivate var title: LocalizedStringResource {
        switch kind {
        case .matchPast: return .reviewRunsKindMatchPast
        case .auto: return .reviewRunsKindAuto
        default: break
        }
        return switch mode {
        case .groups: .reviewRunsModeGroups
        case .lines: .reviewRunsModeLines
        case .share: .reviewRunsModeShare
        case .suggestions: .reviewRunsModeSuggestions
        case .rules: .reviewRunsModeRules
        }
    }
}
