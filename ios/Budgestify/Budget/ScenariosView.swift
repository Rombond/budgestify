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
        AppList(loader) {
            try await $0.listScenarios().ok.body.json
        } content: { scenarios in
            Section {
                ForEach(scenarios, id: \.id) { scenario in
                    RouteLink(.scenario(id: scenario.id)) {
                        Row(title: Text(scenario.name), subtitle: Text(scenario.updatedAt.formatted(date: .abbreviated, time: .omitted))) {
                            SolidTile("lightbulb", .hueVioletSolid)
                        } trailing: {
                            EmptyView()
                        }
                    }
                }
            } footer: {
                if !scenarios.isEmpty { Text(.whatIfFooter) }
            }
            .listRowBackground(Color.card)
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
        .sheet(isPresented: $isAdding) { ScenarioNameForm(scenario: nil) }
    }
}

private struct ScenarioNameForm: View {
    let scenario: API.Scenario?
    @Environment(Connection.self) private var connection
    @State private var name = ""
    @FocusState private var isFocused: Bool

    var body: some View {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(scenario == nil ? .whatIfNew : .whatIfRename, canSave: !trimmed.isEmpty) {
            _ = try await connection.write { [scenario] client in
                if let scenario {
                    var input = scenario.input
                    input.name = trimmed
                    _ = try await client.updateScenario(path: .init(scenarioId: scenario.id), body: .json(input)).ok
                } else {
                    _ = try await client.createScenario(body: .json(.init(name: trimmed))).created
                }
            }
        } content: {
            Section { TextField(text: $name) { Text(.whatIfName) }.focused($isFocused).listRowBackground(Color.card) }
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
        case name
        case line(API.ScenarioLine?)
        case stop, history
        var id: Self { self }
    }

    let scenarioID: String
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.amounts) private var amounts
    @Environment(Router.self) private var router
    @State private var loader = Loader<Content>()
    @State private var submitter = Submitter()
    @State private var sheet: Sheet?
    @State private var asksToDelete = false

    var body: some View {
        let month = directory.today.monthText
        AppList(loader, key: month) { [scenarioID] client in
            async let scenario = client.getScenario(path: .init(scenarioId: scenarioID)).ok.body.json
            async let evaluation = client.evaluateScenario(path: .init(scenarioId: scenarioID), query: .init(month: month)).ok.body.json
            async let budget = client.getLeftToLive(query: .init(month: month)).ok.body.json
            return try await Content(scenario: scenario, evaluation: evaluation, budget: budget)
        } content: { content in
            let scenario = content.scenario
            BareSection { Text(scenario.name).font(.largeTitle.bold()).frame(maxWidth: .infinity, alignment: .leading).accessibilityAddTraits(.isHeader) }
            let totals = content.budget.together ?? content.budget.totals
            let main = totals.main(directory.currency)?.currency ?? directory.currency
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
                        sheet = .line(line)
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
                    var input = scenario.input
                    input.lines?.remove(atOffsets: offsets)
                    save(input)
                }
                ForEach(scenario.removeChargeIds.compactMap(directory.charge), id: \.id) { charge in
                    Button {
                        sheet = .stop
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
                    var input = scenario.input
                    input.removeChargeIds?.removeAll { gone.contains($0) }
                    save(input)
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
            BareSection {
                VStack(spacing: 10) {
                    Button {
                        sheet = .line(nil)
                    } label: {
                        Text(.whatIfAddLine)
                    }.buttonStyle(.soft)
                    Button {
                        sheet = .stop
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
                        sheet = .name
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
        .sheet(item: $sheet) { sheet in
            if let scenario = loader.value?.scenario {
                Group {
                    switch sheet {
                    case .name: ScenarioNameForm(scenario: scenario)
                    case .line(let line): ScenarioLineForm(scenario: scenario, line: line, today: directory.today)
                    case .stop: StopCharge(scenario: scenario)
                    case .history: HistoryView { [scenarioID] in try await $0.getScenarioHistory(path: .init(scenarioId: scenarioID)).ok.body.json }
                    }
                }
                .environment(directory)
            }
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
            UsageBar(ratio: now.minor > with.minor ? max(with.ratio(to: now), 0) : 1, color: .accent, height: 10)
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

    private func save(_ input: API.ScenarioInput) {
        Task { await submitter.run { _ = try await connection.write { [scenarioID] in try await $0.updateScenario(path: .init(scenarioId: scenarioID), body: .json(input)).ok } } }
    }
}

extension API.Scenario {
    /// An update replaces all of it.
    var input: API.ScenarioInput {
        .init(householdId: householdId, name: name, removeChargeIds: removeChargeIds, lines: lines.map(\.input), categories: categories)
    }
}

extension API.ScenarioLine {
    var input: API.ScenarioLineInput { .init(chargeId: chargeId, name: name, kind: kind, amount: amount, schedule: schedule) }
}

private struct ScenarioLineForm: View {
    let scenario: API.Scenario
    let line: API.ScenarioLine?
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @Environment(\.dismiss) private var dismiss
    @State private var submitter = Submitter()
    @State private var kind: API.ScenarioLineKind
    @State private var name: String
    @State private var amount: String
    @State private var schedule: API.Schedule

    init(scenario: API.Scenario, line: API.ScenarioLine?, today: Day) {
        self.scenario = scenario
        self.line = line
        _kind = State(initialValue: line?.kind ?? .charge)
        _name = State(initialValue: line?.name ?? "")
        _amount = State(initialValue: line?.amount.fieldText() ?? "")
        _schedule = State(initialValue: line?.schedule ?? API.Schedule(every: 1, unit: .month, start: today.firstOfMonth))
    }

    var body: some View {
        let currency = line?.amount.currency ?? directory.currency
        let typed = Money(typed: amount, currency: currency).flatMap { $0.minor > 0 ? $0 : nil }
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        FormSheet(.whatIfLine, canSave: typed != nil && !trimmed.isEmpty && schedule.isValid, typed: [amount, name]) {
            guard let typed else { return }
            var input = scenario.input
            let new = API.ScenarioLineInput(chargeId: line?.chargeId, name: trimmed, kind: kind, amount: typed, schedule: schedule)
            var lines = scenario.lines.map { $0.id == line?.id ? new : $0.input }
            if line == nil { lines.append(new) }
            input.lines = lines
            _ = try await connection.write { [scenario, input] in try await $0.updateScenario(path: .init(scenarioId: scenario.id), body: .json(input)).ok }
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
            Section { TextField(text: $name) { Text(.whatIfName) }.listRowBackground(Color.card) }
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
        var input = scenario.input
        input.lines = scenario.lines.filter { $0.id != line.id }.map(\.input)
        Task { [input] in
            let isRemoved = await submitter.run {
                _ = try await connection.write { [scenario] in try await $0.updateScenario(path: .init(scenarioId: scenario.id), body: .json(input)).ok }
            }
            if isRemoved { dismiss() }
        }
    }
}

/// Chooses the Recurring charges the scenario does without.
private struct StopCharge: View {
    let scenario: API.Scenario
    @Environment(Connection.self) private var connection
    @Environment(Directory.self) private var directory
    @State private var stopped: Set<String>

    init(scenario: API.Scenario) {
        self.scenario = scenario
        _stopped = State(initialValue: Set(scenario.removeChargeIds))
    }

    /// Those of the plan the scenario starts from: the Household's shared ones, or the User's own.
    private var charges: [API.RecurringCharge] {
        directory.charges.filter { charge in scenario.householdId.map { charge.shared && charge.householdId == $0 } ?? !charge.shared }
    }

    var body: some View {
        FormSheet(.whatIfStop, canSave: true) {
            var input = scenario.input
            // a charge deleted since would make the server refuse the whole scenario
            input.removeChargeIds = stopped.filter { id in charges.contains { $0.id == id } }.sorted()
            _ = try await connection.write { [scenario, input] in try await $0.updateScenario(path: .init(scenarioId: scenario.id), body: .json(input)).ok }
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
