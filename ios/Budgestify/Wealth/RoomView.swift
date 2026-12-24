import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What can still be contributed this year to each kind of registered Account.
struct RoomView: View {
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.RoomStatus]>()
    @Environment(Connection.self) private var connection
    @State private var submitter = Submitter()
    /// Recorded once: they stay on screen until the figures are read again.
    @State private var confirmed: Set<String> = []
    @State private var isEditing = false
    @State private var chosenYear: Int?

    var body: some View {
        let year = chosenYear ?? directory.today.year
        AppList(loader, key: year) {
            try await $0.getContributionRoom(query: .init(year: year)).ok.body.json
        } header: {
            BareSection { PeriodPicker(title: String(year), previous: .roomPrevious, next: .roomNext) { chosenYear = year + $0 } }
        } content: { rooms in
            ForEach(rooms, id: \.subtype) { room in
                Section {
                    RoomCard(room: room)
                    ForEach(room.toConfirm, id: \.transactionId) { inflow in
                        VStack(alignment: .leading, spacing: 4) {
                            Row(title: Text(inflow.description), subtitle: Text(inflow.date.formatted(.dateTime.day().month(.abbreviated)))) {
                                EmptyView()
                            } trailing: {
                                AmountText(movement: inflow.amount)
                            }
                            Button {
                                confirm(inflow)
                            } label: {
                                Text(.roomConfirm)
                            }
                            .buttonStyle(.borderless)
                            .about(Text(inflow.description))
                            .disabled(submitter.isBusy || confirmed.contains(inflow.transactionId))
                        }
                    }
                } footer: {
                    let isLast = room.subtype == rooms.last?.subtype
                    if isLast || !room.toConfirm.isEmpty {
                        VStack(alignment: .leading, spacing: 8) {
                            if !room.toConfirm.isEmpty { Text(.roomConfirmHint) }
                            if isLast { Text(.roomFooter) }
                        }
                    }
                }
                .listRowBackground(Color.card)
            }
        }
        .failureAlert(submitter)
        .screenTitle(.roomTitle)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    isEditing = true
                } label: {
                    Label {
                        Text(.roomEnter)
                    } icon: {
                        Image(systemName: "pencil")
                    }
                }.disabled(loader.value?.isEmpty != false || loader.key != AnyHashable(year))
            }
        }
        .sheet(isPresented: $isEditing) {
            if let rooms = loader.value, let first = rooms.first {
                RoomForm(rooms: rooms, year: year, subtype: (rooms.first { $0.limit == nil } ?? first).subtype).environment(directory)
            }
        }
    }

    /// Records the inflow as a contribution, which then counts.
    private func confirm(_ inflow: API.PossibleContribution) {
        Task {
            let isRecorded = await submitter.run {
                _ = try await connection.write {
                    try await $0.createOperation(
                        path: .init(accountId: inflow.accountId), body: .json(.init(kind: .contribution, date: inflow.date, amount: inflow.amount))
                    ).created
                }
            }
            if isRecorded { confirmed.insert(inflow.transactionId) }
        }
    }

    private struct RoomCard: View {
        let room: API.RoomStatus
        @Environment(\.amounts) private var amounts

        var body: some View {
            VStack(alignment: .leading, spacing: 4) {
                Text(room.subtype.title).font(.headline)
                if let limit = room.limit, let remaining = room.remaining {
                    Text(room.status == .over ? .roomOver : .roomLeft).font(.subheadline).foregroundStyle(.secondaryInk)
                    AmountText(remaining.magnitude).font(.title.bold()).foregroundStyle(room.status == .over ? AnyShapeStyle(.danger) : AnyShapeStyle(.ink))
                    UsageBar(ratio: room.used.ratio(to: limit), color: room.status == .over ? .danger : room.subtype.hue.solid, height: 10).padding(.vertical, 4)
                    Text(.roomContributed(used: amounts(room.used), limit: amounts(limit))).font(.footnote).foregroundStyle(.secondaryInk)
                } else {
                    Text(.roomContributedOnly(used: amounts(room.used))).font(.title3.weight(.semibold))
                    Text(.roomNotSet).font(.footnote).foregroundStyle(.secondaryInk)
                }
                UnconvertedNote(count: room.unconverted)
                // what is left may be less than it looks
                if room.notReported { Text(.roomNotReported).font(.footnote).foregroundStyle(.danger) }
                if !room.toConfirm.isEmpty, let used = room.withToConfirm {
                    Text(.roomToConfirm(count: room.toConfirm.count, total: amounts(used))).font(.footnote)
                    if let limit = room.limit, limit.currency == used.currency, used.minor > limit.minor {
                        Text(.roomCouldExceed).font(.footnote).foregroundStyle(.danger)
                    }
                }
            }
            .padding(.vertical, 6)
            .accessibilityElement(children: .combine)
        }
    }
}

extension API.RoomSubtype {
    var title: String { Bundle.main.localizedString(forKey: "room.subtype.\(rawValue)", value: rawValue.uppercased(), table: nil) }
    var hue: Hue {
        switch self {
        case .tfsa: .teal
        case .rrsp: .blue
        case .fhsa: .violet
        }
    }
}
