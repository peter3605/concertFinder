import SwiftUI

// Compiled by the app and by the widget extension (CF-B46), so there is one
// component and one set of rules. Each target's asset catalog holds its own copy
// of `SpotifyLogo`.

/// "Powered by Spotify" attribution.
///
/// Required on any surface showing Spotify-derived data — the feed, event
/// cards, the artists screen. It lives here as one component precisely so a
/// screen added later cannot forget it (plan §6).
///
/// ## The mark is Spotify's asset, and every number here comes from their guidelines
///
/// The wordmark may not be recreated, so `SpotifyLogo` in the asset catalogue
/// is the official file from Spotify's brand resource kit, unmodified. Four
/// rules shape what is below, and none of them is a matter of taste:
///
/// - **Full logo, not the icon.** Partner integrations use the icon+wordmark
///   lockup; the bare icon is only allowed when it stands in as an app icon on
///   a device's home screen, which is not this.
/// - **Minimum 70pt wide** for the full logo (the icon alone has a separate,
///   smaller 21pt floor that does not apply here). The old placeholder was
///   16pt, under even that.
/// - **Clear space of half the mark's height** on every side, to keep it away
///   from competing elements.
/// - **Colourway.** Spotify green is restricted to black or white
///   backgrounds. Attribution sits on `systemGroupedBackground`, which is
///   neither in either appearance, so the monochrome black and white variants
///   are the compliant choice — carried by the asset catalogue's light/dark
///   appearance slots rather than by tinting one file.
///
/// That last point is why `.foregroundStyle(.secondary)` applies to the label
/// only. Applying it to the image would recolour the mark to a translucent
/// grey, which is a modification of the logo and not one of the approved
/// colourways — the muted look has to come from choosing the right asset, not
/// from an opacity.
///
/// The label reads "Powered by" rather than "Powered by Spotify" because the
/// full logo already contains the wordmark; the old text plus this asset would
/// say Spotify twice.
struct SpotifyAttribution: View {
    /// Spotify's stated floor for the full logo. Scaled with the text so it
    /// holds at accessibility sizes rather than being dwarfed by the label —
    /// scaling up is fine, and the `@ScaledMetric` base is the minimum, so it
    /// never scales below it.
    @ScaledMetric(relativeTo: .caption2) private var logoWidth: CGFloat = 70

    /// From the asset's own viewBox (823.46 × 225.25). Hard-coding the ratio
    /// keeps the mark from being stretched if the frame is ever given both
    /// dimensions.
    private static let logoAspectRatio: CGFloat = 823.46 / 225.25

    private var logoHeight: CGFloat { logoWidth / Self.logoAspectRatio }

    /// Half the mark's height, per the guidelines' exclusion zone.
    private var clearSpace: CGFloat { logoHeight / 2 }

    var body: some View {
        HStack(spacing: clearSpace) {
            Text("Powered by")
                .font(.caption2)
                .foregroundStyle(.secondary)
            Image("SpotifyLogo")
                .resizable()
                // .original, not .template: a template render would take the
                // foreground colour and defeat the point of shipping the two
                // approved colourways.
                .renderingMode(.original)
                .scaledToFit()
                .frame(width: logoWidth, height: logoHeight)
        }
        .padding(clearSpace)
        // One element: the mark and the label say the same thing together, so
        // VoiceOver should read the phrase once rather than announcing an
        // image beside it.
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Powered by Spotify")
    }
}
