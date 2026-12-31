import AppKit
import SwiftUI

struct KubaiIcon: View {
    let name: String
    let size: CGFloat
    let tint: Color?

    init(_ name: String, size: CGFloat = 18, tint: Color? = nil) {
        self.name = name
        self.size = size
        self.tint = tint
    }

    static let fallbackSymbols: [String: String] = [
        "search": "magnifyingglass",
        "smile": "face.smiling",
        "send": "paperplane",
        "bell": "bell",
        "more-horizontal": "ellipsis",
        "plus": "plus",
        "x": "xmark",
        "check": "checkmark",
        "arrow-up": "arrow.up",
        "crosshair": "scope",
        "message-circle": "message",
        "message-square": "text.bubble",
        "reply": "arrow.uturn.left",
        "corner-up-left": "arrow.uturn.left",
        "users": "person.2",
        "user": "person",
        "pin": "pin",
        "sliders": "slider.horizontal.3",
        "settings": "gearshape",
        "clock": "clock",
        "sparkles": "sparkles",
        "heart": "heart",
        "eye": "eye",
        "chevron-left": "chevron.left",
        "chevron-right": "chevron.right",
        "chevron-down": "chevron.down",
        "loader-circle": "arrow.triangle.2.circlepath",
        "rotate-cw": "arrow.clockwise",
        "circle-alert": "exclamationmark.circle",
        "info": "info.circle",
        "wifi-off": "wifi.slash",
        "palette": "paintpalette",
        "cursor": "cursorarrow",
    ]

    private static let imageCache: NSCache<NSString, NSImage> = {
        let cache = NSCache<NSString, NSImage>()
        cache.countLimit = 128
        return cache
    }()

    private static var missingNames = Set<String>()
    private static let cacheLock = NSLock()

    private static func templateImage(named name: String) -> NSImage? {
        cacheLock.lock()
        if let cached = imageCache.object(forKey: name as NSString) {
            cacheLock.unlock()
            return cached
        }
        if missingNames.contains(name) {
            cacheLock.unlock()
            return nil
        }
        cacheLock.unlock()

        var url = Bundle.main.url(forResource: name, withExtension: "svg", subdirectory: "kubai-icons")
        if url == nil {
            url = Bundle.main.resourceURL?.appendingPathComponent("kubai-icons/\(name).svg")
        }
        guard let fileURL = url, let img = NSImage(contentsOf: fileURL) else {
            cacheLock.lock()
            if missingNames.count > 256 { missingNames.removeAll() }
            missingNames.insert(name)
            cacheLock.unlock()
            return nil
        }

        img.isTemplate = true
        cacheLock.lock()
        imageCache.setObject(img, forKey: name as NSString)
        cacheLock.unlock()
        return img
    }

    var body: some View {
        if let img = Self.templateImage(named: name) {
            tinted(
                Image(nsImage: img)
                    .renderingMode(.template)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
                    .frame(width: size, height: size)
            )
        } else {
            tinted(
                Image(systemName: Self.fallbackSymbols[name] ?? "circle")
                    .renderingMode(.template)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
                    .frame(width: size, height: size)
            )
        }
    }

    @ViewBuilder
    private func tinted<V: View>(_ view: V) -> some View {
        if let tint {
            view.foregroundStyle(tint)
        } else {
            view
        }
    }
}
