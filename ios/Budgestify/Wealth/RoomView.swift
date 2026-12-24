import BudgestifyAPI
import BudgestifyCore
import BudgestifyValues
import SwiftUI

/// What can still be contributed this year to each kind of registered Account.
struct RoomView: View {
    @Environment(Directory.self) private var directory
    @State private var loader = Loader<[API.RoomStatus]>()
    @State private var isEditing = false

    var body: some View {
        let year = directory.today.year
        AppList(loader, key: year) {
            try await $0.getContributionRoom(query: .init(year: year)).ok.body.json
        } content: { rooms in
            ForEach(rooms, id: \.subtype) { room in
                Section {
                    RoomCard(room: room).listRowBackground(Color.card)
                } footer: {
                    if room.subtype == rooms.last?.subtype { Text(.roomFooter) }
                }
            }
        }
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
                }.disabled(loader.value?.isEmpty != false)
            }
        }
        .sheet(isPresented: $isEditing) {
            if let rooms = loader.value, let first = rooms.first {
                RoomForm(rooms: rooms, year: year, subtype: (rooms.first { $0.limit == nil } ?? first).subtype).environment(directory)
            }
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
