import SwiftUI

struct MainView: View {
    var body: some View {
        TabView {
            Tab(.tabHome, systemImage: "house") { Text(.tabHome) }
            Tab(.tabTransactions, systemImage: "arrow.left.arrow.right") { Text(.tabTransactions) }
        }
    }
}
