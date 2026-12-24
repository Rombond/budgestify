import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// The ideas tried on the budget without touching it.
struct ScenariosView: View {
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.Scenario]>()
    @State private var isAdding = false

    var body: some View {
        let homes = directory.homes.map(\.id)
        AppList(loader, key: homes) { client in
            var all = try await client.listScenarios().ok.body.json
            for id in homes { all += try await client.listScenarios(query: .init(householdId: id)).ok.body.json }
            return all
        } content: { scenarios in
            let owners = ([nil] + homes).filter { owner in scenarios.contains { $0.householdId == owner } }
            ForEach(owners, id: \.self) { owner in
                Section {
                    ForEach(scenarios.filter { $0.householdId == owner }, id: \.id) { scenario in
                        RouteLink(.scenario(id: scenario.id)) {
                            Row(title: Text(scenario.name), subtitle: Text(scenario.updatedAt.formatted(date: .abbreviated, time: .omitted))) {
                                SolidTile("lightbulb", .hueVioletSolid)
                            } trailing: {
                                EmptyView()
                            }
                        }
                    }
                } header: {
                    // one group needs no name when it is the User's own
                    if owners != [nil] { GroupTitle(title: directory.household(owner)?.name ?? String(localized: .capFormMine)) }
                } footer: {
                    if owner == owners.last { Text(.whatIfFooter) }
                }
                .listRowBackground(Color.card)
            }
        }
        .overlay {
            if loader.value?.isEmpty == true {
                MessageState(look: Look("lightbulb", .violet), title: .whatIfNoneTitle, message: .whatIfNoneMessage) {
                    Button {
                        isAdding = true
                    } label: {
                        Text(.whatIfNew).mainAction()
                    }.buttonStyle(.main)
                }
            }
        }
        .screenTitle(.whatIfTitle)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    isAdding = true
                } label: {
                    Label {
                        Text(.whatIfNew)
                    } icon: {
                        Image(systemName: "plus")
                    }
                }
            }
        }
        .sheet(isPresented: $isAdding) { ScenarioNameForm(scenario: nil).environment(directory) }
    }
}

private struct ScenarioNameForm: View {
    let scenario: API.Scenario?
    var saved: (API.Scenario) -> Void = { _ in }
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var name = ""
    @State private var householdID: String?
    @FocusState private var isFocused: Bool

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(scenario == nil ? .whatIfNew : .whatIfRename, canSave: !trimmed.isEmpty, typed: [name]) {
            if let scenario {
                var input = try await scenario.input(connection, directory)
                input.name = trimmed
                saved(try await connection.update(scenario, input))
            } else {
                _ = try await connection.write { [householdID] in try await $0.createScenario(body: .json(.init(householdId: householdID, name: trimmed))).created }
            }
        } content: {
            Section { TextField(text: $name) { Text(.whatIfName) }.accessibilityLabel(Text(.whatIfName)).focused($isFocused).listRowBackground(Color.card) }
            if scenario == nil { ScopePicker(householdID: $householdID) }
        }
        .presentationDetents([.medium])
        .onAppear {
            name = scenario?.name ?? ""
            isFocused = true
        }
    }
}

/// One idea: what would be left with it, and the lines that make it.
struct ScenarioView: View {
    struct Content: Sendable {
        let scenario: API.Scenario
        let evaluation: API.ScenarioEvaluation
        let budget: API.LeftToLive
    }
    private enum Sheet: Hashable, Identifiable {
        // each with the scenario it was opened on: the lines get new ids whenever it is saved
        case name(API.Scenario)
        case line(API.Scenario, API.ScenarioLine?)
        case stop(API.Scenario)
        case history
        var id: Self { self }
    }

    let scenarioID: String
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @Environment(Router.self) private var router
    @State private var loader = Loader<Content>()
    @State private var month: Day?
    @State private var submitter = Submitter()
    @State private var sheet: Sheet?
    @State private var asksToDelete = false

    var body: some View {
        let shown = month ?? directory.today
        AppList(loader, key: shown.firstOfMonth) { [scenarioID, month = shown.monthText] client in
            let scenario = try await client.getScenario(path: .init(scenarioId: scenarioID)).ok.body.json
            async let evaluation = client.evaluateScenario(path: .init(scenarioId: scenarioID), query: .init(month: month)).ok.body.json
            // a Household's scenario moves the figure of the Household
            async let budget = client.getLeftToLive(query: .init(householdId: scenario.householdId, month: month)).ok.body.json
            return try await Content(scenario: scenario, evaluation: evaluation, budget: budget)
        } header: {
            BareSection {
                VStack(alignment: .leading, spacing: 12) {
                    if let scenario = loader.value?.scenario {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(scenario.name).font(.largeTitle.bold()).accessibilityAddTraits(.isHeader)
                            if let home = directory.household(scenario.householdId) { Text(home.name).foregroundStyle(.secondaryInk) }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    // an idea often starts later than this month
                    MonthPicker(
                        month: Binding {
                            shown
                        } set: {
                            month = $0
                        })
                }
            }
        } content: { content in
            let scenario = content.scenario
            let totals = content.budget.together ?? content.budget.totals
            let usual = directory.household(scenario.householdId)?.referenceCurrency ?? directory.currency
            let main = totals.main(usual)?.currency ?? usual
            // nothing is converted: a change in another currency has its own comparison
            let others = content.evaluation.delta.filter { $0.currency != main && $0.leftToLive.minor != 0 }.map(\.currency)
            ForEach([main] + others, id: \.self) { currency in
                let none = Money(minor: 0, currency: currency)
                Section {
                    comparison(
                        totals.first { $0.currency == currency }?.leftToLive ?? none, content.evaluation.delta.first { $0.currency == currency }?.leftToLive ?? none
                    ).listRowBackground(Color.card)
                }
            }
            Section {
                if scenario.lines.isEmpty, scenario.removeChargeIds.isEmpty { Text(.whatIfNoChange).foregroundStyle(.secondaryInk) }
                ForEach(scenario.lines, id: \.id) { line in
                    Button {
                        sheet = .line(scenario, line)
                    } label: {
                        Row(title: Text(line.name), subtitle: Text(line.schedule.pace)) {
                            IconTile(
                                directory.category(directory.charge(line.chargeId)?.categoryId)?.look
                                    ?? Look(line.kind == .income ? "banknote" : "plus.forwardslash.minus", line.kind == .income ? .green : .violet))
                        } trailing: {
                            AmountText(movement: line.kind == .income ? line.amount : line.amount.negated)
                        }
                    }
                    .foregroundStyle(.primary)
                }
                .onDelete { offsets in
                    let gone = offsets.map { scenario.lines[$0].id }
                    save(scenario) { try await scenario.input(connection, directory) { !gone.contains($0.id) } }
                }
                ForEach(scenario.removeChargeIds.compactMap(directory.charge), id: \.id) { charge in
                    Button {
                        sheet = .stop(scenario)
                    } label: {
                        Row(title: Text(charge.name), subtitle: Text(.whatIfStopped)) {
                            IconTile(directory.category(charge.categoryId)?.look ?? .noCategory)
                        } trailing: {
                            AmountText(movement: charge.currentAmount).strikethrough()
                        }
                    }
                    .foregroundStyle(.primary)
                }
                .onDelete { offsets in
                    let gone = offsets.map { scenario.removeChargeIds.filter { directory.charge($0) != nil }[$0] }
                    save(scenario) {
                        var input = try await scenario.input(connection, directory)
                        input.removeChargeIds?.removeAll { gone.contains($0) }
                        return input
                    }
                }
            } header: {
                SectionTitle(.whatIfChanges)
            } footer: {
                VStack(alignment: .leading, spacing: 8) {
                    let ignored = content.evaluation.ignoredChargeIds.count
                    if ignored > 0 { Text(.budgetScenarioIgnored(count: ignored)).foregroundStyle(.danger) }
                    Text(.whatIfFooter)
                }
            }
            .listRowBackground(Color.card)
            Section {
                RouteLink(.comparison(scenarioID: scenarioID, month: shown.firstOfMonth)) {
                    Row(title: Text(.whatIfByCategory)) {
                        SolidTile("chart.bar.xaxis", .hueVioletSolid)
                    } trailing: {
                        if !scenario.categories.isEmpty { Text(scenario.categories.count, format: .number).foregroundStyle(.secondaryInk) }
                    }
                }
            }
            .listRowBackground(Color.card)
            BareSection {
                VStack(spacing: 10) {
                    Button {
                        sheet = .line(scenario, nil)
                    } label: {
                        Text(.whatIfAddLine)
                    }.buttonStyle(.soft)
                    Button {
                        sheet = .stop(scenario)
                    } label: {
                        Text(.whatIfStop)
                    }.buttonStyle(.soft)
                }
            }
        }
        .disabled(submitter.isBusy)
        .failureAlert(submitter)
        .screenTitle(.whatIfTitle)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Button {
                        if let scenario = loader.value?.scenario { sheet = .name(scenario) }
                    } label: {
                        Label {
                            Text(.whatIfRename)
                        } icon: {
                            Image(systemName: "pencil")
                        }
                    }
                    Button {
                        sheet = .history
                    } label: {
                        Label {
                            Text(.detailHistory)
                        } icon: {
                            Image(systemName: "clock.arrow.circlepath")
                        }
                    }
                    Button(role: .destructive) {
                        asksToDelete = true
                    } label: {
                        Label {
                            Text(.actionDelete)
                        } icon: {
                            Image(systemName: "trash")
                        }
                    }
                } label: {
                    Label {
                        Text(.actionMore)
                    } icon: {
                        Image(systemName: "ellipsis")
                    }
                }
                .confirmationDialog(Text(.whatIfDeleteQuestion), isPresented: $asksToDelete, titleVisibility: .visible) {
                    Button(role: .destructive) {
                        Task {
                            let isDeleted = await submitter.run {
                                _ = try await connection.write { [scenarioID] in try await $0.deleteScenario(path: .init(scenarioId: scenarioID)).noContent }
                            }
                            if isDeleted { router.close(.scenario(id: scenarioID)) }
                        }
                    } label: {
                        Text(.actionDelete)
                    }
                }
            }
        }
        .sheet(item: $sheet) { sheet in
            Group {
                switch sheet {
                case .name(let scenario): ScenarioNameForm(scenario: scenario, saved: saved)
                case .line(let scenario, let line): ScenarioLineForm(scenario: scenario, line: line, saved: saved, today: directory.today)
                case .stop(let scenario): StopCharge(scenario: scenario, saved: saved)
                case .history: HistoryView { [scenarioID] in try await $0.getScenarioHistory(path: .init(scenarioId: scenarioID)).ok.body.json }
                }
            }
            .environment(directory)
        }
    }

    /// Starts from the figure of the Budget tab, and moves it by what the scenario changes.
    private func comparison(_ now: Money, _ delta: Money) -> some View {
        let with = Money.sum([now, delta]) ?? now
        return VStack(alignment: .leading, spacing: 10) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .top) {
                    figure(.whatIfToday, now, .leading)
                    Spacer()
                    figure(.whatIfWith, with, .trailing).foregroundStyle(with.isNegative ? AnyShapeStyle(.danger) : AnyShapeStyle(.accent))
                }
                VStack(alignment: .leading, spacing: 8) {
                    figure(.whatIfToday, now, .leading)
                    figure(.whatIfWith, with, .leading).foregroundStyle(with.isNegative ? AnyShapeStyle(.danger) : AnyShapeStyle(.accent))
                }
            }
            UsageBar(ratio: with.isNegative ? 0 : now.minor > with.minor ? with.ratio(to: now) : 1, color: .accent, height: 10)
            Text(delta.isZero ? .whatIfSame : delta.isNegative ? .whatIfLess(amount: amounts(delta.magnitude)) : .whatIfMore(amount: amounts(delta)))
                .font(.subheadline).foregroundStyle(delta.isNegative ? AnyShapeStyle(.danger) : AnyShapeStyle(.secondaryInk))
        }
        .padding(.vertical, 8)
        .accessibilityElement(children: .combine)
    }

    private func figure(_ title: LocalizedStringResource, _ amount: Money, _ alignment: HorizontalAlignment) -> some View {
        VStack(alignment: alignment, spacing: 0) {
            Text(title).font(.subheadline).foregroundStyle(.secondaryInk)
            AmountText(amount).font(.title2.bold())
        }
    }

    private func save(_ scenario: API.Scenario, _ input: @escaping () async throws -> API.ScenarioInput) {
        Task { await submitter.run { saved(try await connection.update(scenario, input())) } }
    }

    /// The next change starts from what was just saved; the figures follow when they are read again.
    private func saved(_ scenario: API.Scenario) {
        guard let content = loader.value else { return }
        loader.replace(Content(scenario: scenario, evaluation: content.evaluation, budget: content.budget))
    }
}

extension API.Scenario {
    /// Whether a Recurring charge is of the plan the scenario starts from: the Household's shared ones, or the User's own.
    fileprivate func covers(_ charge: API.RecurringCharge) -> Bool { householdId.map { charge.shared && charge.householdId == $0 } ?? !charge.shared }
    /// A line that replaces a Recurring charge deleted since, or moved to another plan, no longer counts.
    fileprivate func isUsable(_ line: API.ScenarioLine, _ directory: Directory) -> Bool { line.chargeId == nil || directory.charge(line.chargeId).map(covers) == true }

    fileprivate func isUsable(_ change: API.ScenarioCategoryOverride, _ directory: Directory) -> Bool {
        directory.category(change.categoryId).map { householdId == nil || $0.householdID == householdId } == true
    }

    /// An update replaces all of it: it is built on what the server has now. The server refuses one that names what no longer counts.
    func input(_ connection: Connection, _ directory: Directory, keeping isKept: (API.ScenarioLine) -> Bool = { _ in true }) async throws -> API.ScenarioInput {
        let now = try await Failure.unwrapping { try await connection.serverClient.getScenario(path: .init(scenarioId: id)).ok.body.json }
        guard now == self else {
            connection.changed()
            throw Failure.refused(APIRefusal(status: 409, code: "scenario_changed"))
        }
        let isAllKnown =
            removeChargeIds.allSatisfy { directory.charge($0).map(covers) == true } && lines.allSatisfy { isUsable($0, directory) }
            && categories.allSatisfy { isUsable($0, directory) }
        if !isAllKnown {
            // deleted, or added by someone else since the last reading: only the server knows
            await directory.load(isStrict: true)
            if let failure = directory.failure { throw failure }
        }
        return .init(
            householdId: householdId, name: name, removeChargeIds: removeChargeIds.filter { directory.charge($0).map(covers) == true },
            lines: lines.filter { isKept($0) && isUsable($0, directory) }.map(\.input), categories: categories.filter { isUsable($0, directory) })
    }
}

extension Connection {
    func update(_ scenario: API.Scenario, _ input: API.ScenarioInput) async throws -> API.Scenario {
        try await write { try await $0.updateScenario(path: .init(scenarioId: scenario.id), body: .json(input)).ok.body.json }
    }
}

extension API.ScenarioLine {
    var input: API.ScenarioLineInput { .init(chargeId: chargeId, name: name, kind: kind, amount: amount, schedule: schedule) }
}

private struct ScenarioLineForm: View {
    let scenario: API.Scenario
    let line: API.ScenarioLine?
    let saved: (API.Scenario) -> Void
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    @State private var kind: API.ScenarioLineKind
    @State private var name: String
    @State private var amount: String
    @State private var schedule: API.Schedule

    init(scenario: API.Scenario, line: API.ScenarioLine?, saved: @escaping (API.Scenario) -> Void, today: Day) {
        self.scenario = scenario
        self.saved = saved
        self.line = line
        _kind = State(initialValue: line?.kind ?? .charge)
        _name = State(initialValue: line?.name ?? "")
        _amount = State(initialValue: line?.amount.fieldText() ?? "")
        _schedule = State(initialValue: line?.schedule ?? API.Schedule(every: 1, unit: .month, start: today.firstOfMonth))
    }

    var body: some View {
        let currency = line?.amount.currency ?? directory.household(scenario.householdId)?.referenceCurrency ?? directory.currency
        let typed = Money(typed: amount, currency: currency).flatMap { $0.minor > 0 ? $0 : nil }
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(.whatIfLine, canSave: typed != nil && !trimmed.isEmpty && schedule.isValid, typed: [amount, name]) {
            guard let typed else { return }
            var input = try await scenario.input(connection, directory)
            // one whose Recurring charge was deleted becomes a line of its own
            let new = API.ScenarioLineInput(
                chargeId: directory.charge(line?.chargeId).flatMap { scenario.covers($0) ? $0.id : nil }, name: trimmed, kind: kind, amount: typed, schedule: schedule)
            var lines = scenario.lines.filter { $0.id == line?.id || scenario.isUsable($0, directory) }.map { $0.id == line?.id ? new : $0.input }
            if line == nil { lines.append(new) }
            input.lines = lines
            saved(try await connection.update(scenario, input))
        } content: {
            BareSection {
                VStack(spacing: 16) {
                    Picker(selection: $kind) {
                        Text(.entryExpense).tag(API.ScenarioLineKind.charge)
                        Text(.entryIncome).tag(API.ScenarioLineKind.income)
                    } label: {
                        Text(.whatIfLine)
                    }
                    .pickerStyle(.segmented)
                    AmountField(text: $amount, currency: currency)
                }
            }
            Section { TextField(text: $name) { Text(.whatIfName) }.accessibilityLabel(Text(.whatIfName)).listRowBackground(Color.card) }
            ScheduleFields(schedule: $schedule)
            if let line {
                Section {
                    Button(role: .destructive) {
                        remove(line)
                    } label: {
                        Text(.whatIfRemoveLine).frame(maxWidth: .infinity)
                    }
                    .tint(.danger)
                    .disabled(submitter.isBusy)
                }
                .listRowBackground(Color.card)
            }
        }
        .failureAlert(submitter)
    }
}

extension ScenarioLineForm {
    fileprivate func remove(_ line: API.ScenarioLine) {
        Task {
            let isRemoved = await submitter.run { saved(try await connection.update(scenario, scenario.input(connection, directory) { $0.id != line.id })) }
            if isRemoved { dismiss() }
        }
    }
}

/// Chooses the Recurring charges the scenario does without.
private struct StopCharge: View {
    let scenario: API.Scenario
    let saved: (API.Scenario) -> Void
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var stopped: Set<String>

    init(scenario: API.Scenario, saved: @escaping (API.Scenario) -> Void) {
        self.scenario = scenario
        self.saved = saved
        _stopped = State(initialValue: Set(scenario.removeChargeIds))
    }

    private var charges: [API.RecurringCharge] {
        // one that a line already replaces cannot be stopped too
        let replaced = scenario.lines.compactMap(\.chargeId)
        return directory.charges.filter { charge in !replaced.contains(charge.id) && scenario.covers(charge) }
    }

    var body: some View {
        FormSheet(.whatIfStop, canSave: true) {
            var input = try await scenario.input(connection, directory)
            input.removeChargeIds = stopped.filter { id in charges.contains { $0.id == id } }.sorted()
            saved(try await connection.update(scenario, input))
        } content: {
            Section {
                ForEach(charges.filter { !$0.archived || stopped.contains($0.id) }, id: \.id) { charge in
                    Toggle(
                        isOn: Binding {
                            stopped.contains(charge.id)
                        } set: {
                            if $0 { stopped.insert(charge.id) } else { stopped.remove(charge.id) }
                        }
                    ) {
                        Row(title: Text(charge.name), subtitle: Text(charge.schedule.summary)) {
                            IconTile(directory.category(charge.categoryId)?.look ?? .noCategory)
                        } trailing: {
                            AmountText(movement: charge.currentAmount)
                        }
                    }
                }
            }
            .listRowBackground(Color.card)
        }
    }
}
