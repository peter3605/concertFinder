import SwiftUI
import WidgetKit

// The next-saved-show widget (CF-B46, docs/specs/widget.md). It reads the file
// the app writes into the App Group container and nothing else: no network, no
// images but the Spotify mark, no session. What it shows and when is decided
// by `NextShow` and `ShowDisplay` in Shared/, which the unit tests reach.

struct NextShowEntry: TimelineEntry {
    let date: Date
    let file: SharedShows?
}

struct NextShowProvider: TimelineProvider {
    func placeholder(in context: Context) -> NextShowEntry {
        NextShowEntry(date: .now, file: Self.sample)
    }

    func getSnapshot(in context: Context, completion: @escaping (NextShowEntry) -> Void) {
        completion(NextShowEntry(date: .now, file: context.isPreview ? Self.sample : SharedShowsStore.appGroup().read()))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<NextShowEntry>) -> Void) {
        let file = SharedShowsStore.appGroup().read()
        let dates = NextShow.entryDates(now: .now, calendar: .current)
        completion(Timeline(entries: dates.map { NextShowEntry(date: $0, file: file) }, policy: .atEnd))
    }

    private static let sample = SharedShows(writtenAt: .now, spotify: false, shows: [
        SharedShow(eventKey: "sample", title: "Your next show", venue: "The Venue", city: "Your city",
                   date: .now.addingTimeInterval(3 * 86_400),
                   localDate: VenueDay.utcDay(of: .now.addingTimeInterval(3 * 86_400)), status: nil)
    ])
}

struct NextShowView: View {
    @Environment(\.widgetFamily) private var family
    @Environment(\.widgetRenderingMode) private var renderingMode
    let entry: NextShowEntry

    private var kind: WidgetFamilyKind {
        switch family {
        case .systemMedium: .medium
        case .accessoryRectangular: .accessoryRectangular
        default: .small
        }
    }

    private var content: WidgetContent {
        WidgetContent.make(file: entry.file, family: kind, now: entry.date, calendar: .current,
                           fullColor: renderingMode == .fullColor)
    }

    var body: some View {
        Group {
            switch content {
            case .signedOut: message(WidgetContent.signedOutText)
            case .empty: message(WidgetContent.emptyText)
            case .show(let show): ShowBody(show: show, kind: kind)
            }
        }
        .containerBackground(for: .widget) { Color(.systemBackground) }
        .widgetURL(url)
    }

    private var url: URL? {
        if case .show(let show) = content { return WidgetLink.url(eventKey: show.eventKey) }
        return nil
    }

    private func message(_ text: String) -> some View {
        Text(text)
            .font(kind == .accessoryRectangular ? .caption : .footnote)
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
    }
}

private struct ShowBody: View {
    let show: ShowDisplay
    let kind: WidgetFamilyKind

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(show.countText)
                .font(kind == .accessoryRectangular ? .caption.weight(.semibold) : .headline)
                .foregroundStyle(kind == .accessoryRectangular ? Color.primary : Color.accentColor)
            Text(show.heading)
                .font(kind == .accessoryRectangular ? .headline : .subheadline.weight(.semibold))
                .lineLimit(kind == .medium ? 2 : 1)
            Text(show.subheading).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            Text(show.dayText).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            if show.showsAttribution {
                Spacer(minLength: 0)
                SpotifyAttribution()
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

@main
struct ConcertFinderWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "ConcertFinderNextShow", provider: NextShowProvider()) { entry in
            NextShowView(entry: entry)
        }
        .configurationDisplayName("Next saved show")
        .description("The next show you saved, and how many days away it is.")
        .supportedFamilies([.systemSmall, .systemMedium, .accessoryRectangular])
    }
}
