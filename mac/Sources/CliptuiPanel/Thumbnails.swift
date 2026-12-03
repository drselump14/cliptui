import AppKit
import ImageIO

/// Image clips scaled down to preview size, decoded once and kept.
/// NSImage(contentsOfFile:) decodes the full-size file lazily on the main
/// thread at each render: ~200ms for a screenshot, on every opening.
@MainActor
enum Thumbnails {
    /// Longest side in pixels: the widest preview (800pt) on a 2x screen.
    private static let maxPixels = 1600
    private static let cache: NSCache<NSString, NSImage> = {
        let c = NSCache<NSString, NSImage>()
        c.countLimit = 64
        return c
    }()

    static func image(_ path: String) -> NSImage? {
        if let img = cache.object(forKey: path as NSString) { return img }
        guard let src = CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil) else { return nil }
        let opts: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: maxPixels,
        ]
        guard let cg = CGImageSourceCreateThumbnailAtIndex(src, 0, opts as CFDictionary) else { return nil }
        let img = NSImage(cgImage: cg, size: NSSize(width: cg.width, height: cg.height))
        cache.setObject(img, forKey: path as NSString)
        return img
    }
}
