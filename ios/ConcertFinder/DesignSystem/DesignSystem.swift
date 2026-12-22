import SwiftUI

/// Spacing, radii and type. Centralised so screens added later inherit the
/// same rhythm rather than each inventing padding.
enum Metrics {
    static let gutter: CGFloat = 16
    static let tight: CGFloat = 8
    static let loose: CGFloat = 24
    static let cardRadius: CGFloat = 14
    static let cardSpacing: CGFloat = 12
}

extension Color {
    /// Semantic colours. Defined against system materials so dark mode and
    /// increased-contrast settings are inherited rather than reimplemented.
    static let cardBackground = Color(.secondarySystemGroupedBackground)
    static let screenBackground = Color(.systemGroupedBackground)
    /// The app's accent. Every bookmark, bell and prominent button reads
    /// `Color.accentColor`, which resolves to the `AccentColor` asset set —
    /// so this constant and that asset carry the same values, and the asset
    /// is the one that ships. They are duplicated because an asset catalogue
    /// cannot read a Swift constant, not because either is optional: without
    /// the asset (and `ASSETCATALOG_COMPILER_GLOBAL_ACCENT_COLOR_NAME` naming
    /// it) `accentColor` falls back to system blue, which is what shipped
    /// while this constant sat unused.
    static let accentGreen = Color(red: 0.11, green: 0.73, blue: 0.33)
}

/// A labelled pill, used for genres and facet values.
struct Pill: View {
    let text: String
    var count: Int?
    var isSelected: Bool = false

    var body: some View {
        HStack(spacing: 4) {
            Text(text)
            if let count {
                Text("\(count)")
                    .foregroundStyle(isSelected ? .primary : .secondary)
                    .monospacedDigit()
            }
        }
        .font(.footnote)
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(isSelected ? Color.accentColor.opacity(0.18) : Color(.tertiarySystemFill))
        .foregroundStyle(isSelected ? Color.accentColor : Color.primary)
        .clipShape(Capsule())
    }
}

/// A banner for a state the user needs to understand, not an error.
///
/// `complete: false` and `retryAfter` are the two that matter: both mean the
/// list is thinner than it should be, and for different reasons the user can
/// act on differently.
struct InfoBanner: View {
    enum Kind {
        case incomplete
        case quotaExhausted(until: Date?)
        case offline(since: Date?)
        /// A request failed. The models all set `error` and, until this
        /// existed, only one screen rendered any of it.
        case error(String)
        /// A manual rescan was refused. `reason` is the server's own wording,
        /// which is the half that says whether the wait is fifteen minutes or
        /// the rest of the UTC day.
        case throttled(reason: String?, until: Date?)
        /// A notification's event key matched nothing in the feed.
        case missingEvent

        var icon: String {
            switch self {
            case .incomplete: return "exclamationmark.triangle"
            case .quotaExhausted: return "clock"
            case .offline: return "wifi.slash"
            case .error: return "exclamationmark.triangle"
            case .throttled: return "clock"
            case .missingEvent: return "questionmark.circle"
            }
        }

        var title: String {
            switch self {
            case .incomplete: return "Partial results"
            case .quotaExhausted: return "Daily limit reached"
            case .offline: return "Offline"
            case .error: return "Couldn't refresh"
            case .throttled: return "Not just yet"
            case .missingEvent: return "Show not in your feed"
            }
        }

        var message: String {
            switch self {
            case .incomplete:
                // The distinction this flag exists to preserve: a quiet week
                // and a truncated scan look identical without saying so.
                return "We couldn't check every artist in your profile this time, so there may be more shows than you see here."
            case .quotaExhausted(let until):
                if let until {
                    return "We've used today's search allowance. New results after \(until.formatted(date: .omitted, time: .shortened))."
                }
                return "We've used today's search allowance. Check back tomorrow."
            case .offline(let since):
                if let since {
                    return "Showing concerts from \(since.relativeDescription)."
                }
                return "Showing the last concerts we loaded."
            case .error(let message):
                return message
            case .throttled(let reason, let until):
                let lead = reason ?? "We checked for you a moment ago."
                if let until {
                    return "\(lead) You can search again after \(until.formatted(date: .omitted, time: .shortened))."
                }
                return "\(lead) Try again in a few minutes."
            case .missingEvent:
                // Both causes, because the app cannot tell them apart and
                // guessing one would be wrong half the time.
                return "That show isn't in your feed right now — it may have passed, or your filters may be hiding it."
            }
        }
    }

    let kind: Kind

    var body: some View {
        HStack(alignment: .top, spacing: Metrics.tight) {
            Image(systemName: kind.icon)
                .foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 2) {
                Text(kind.title).font(.footnote.weight(.semibold))
                Text(kind.message).font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
        }
        .padding(Metrics.gutter)
        .background(Color(.tertiarySystemFill))
        .clipShape(RoundedRectangle(cornerRadius: Metrics.cardRadius, style: .continuous))
        .accessibilityElement(children: .combine)
    }
}

extension Date {
    /// "3h ago", for the snapshot's computed_at.
    var relativeDescription: String {
        let formatter = RelativeDateTimeFormatter()
        formatter.unitsStyle = .abbreviated
        return formatter.localizedString(for: self, relativeTo: Date())
    }

    /// Month heading for the feed's sections.
    var monthHeading: String {
        formatted(.dateTime.month(.wide).year())
    }

    /// The key events are grouped into sections by. Sorts chronologically as
    /// text: "2026-08" < "2026-09" < "2027-01".
    ///
    /// Built from calendar components rather than `.formatted`, because
    /// `.formatted` arranges fields by *locale* and not by the order they are
    /// listed. `.dateTime.year().month(.twoDigits)` renders "08/2026" on a US
    /// device, so sorting the keys as text put "01/2027" above "08/2026" and
    /// stood the feed's month sections on their head -- next year first.
    ///
    /// `Calendar.current` keeps the bucketing *local*, which the cards depend
    /// on: a show at 00:30Z on Sep 1 renders as "Aug 31" in an eastern
    /// timezone and has to sit under August with it.
    var monthKey: String {
        let parts = Calendar.current.dateComponents([.year, .month], from: self)
        return String(format: "%04d-%02d", parts.year ?? 0, parts.month ?? 0)
    }
}
