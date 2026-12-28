// toroid browser renderer (macOS, WKWebView).
//
// Renders one page into viewport-sized PNG tiles plus a structured artifact
// directory. Never produces a full-page image: an 800x6000 capture is ~8 MP and
// gets downscaled by vision providers into something unreadable, so the caller
// asks for tiles (fixed scroll offsets) or a selector (one element per frame).
//
// usage: render <url> <outdir> <width> <height> <maxTiles> <selector|-> <waitMS>
//
// writes, into <outdir>: screenshot-NN.png, manifest.json, dom.html, console.log

import Cocoa
import WebKit

let argv = CommandLine.arguments
guard argv.count >= 8 else {
    FileHandle.standardError.write("usage: render <url> <outdir> <w> <h> <tiles> <selector|-> <waitms>\n".data(using: .utf8)!)
    exit(2)
}
let urlString = argv[1]
let outDir = URL(fileURLWithPath: argv[2], isDirectory: true)
let viewW = CGFloat(Double(argv[3]) ?? 1280)
let viewH = CGFloat(Double(argv[4]) ?? 800)
let maxTiles = max(1, Int(argv[5]) ?? 3)
let selector = argv[6] == "-" ? "" : argv[6]
let waitMS = max(0, Int(argv[7]) ?? 300)

struct Tile: Codable {
    var file: String
    var x: Int
    var y: Int
    var width: Int
    var height: Int
}

struct ImageInfo: Codable {
    var src: String
    var ok: Bool
}

struct Manifest: Codable {
    var title: String
    var url: String
    var scrollWidth: Int
    var scrollHeight: Int
    var viewportWidth: Int
    var viewportHeight: Int
    var tiles: [Tile]
    var console: [String]
    var images: [ImageInfo]
    var errors: [String]
}

final class Renderer: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
    let wv: WKWebView
    var console: [String] = []
    var errors: [String] = []
    var title = ""
    var scrollW = 0
    var scrollH = 0
    var images: [ImageInfo] = []
    var rects: [(CGFloat, CGFloat, CGFloat, CGFloat)] = []
    var tiles: [Tile] = []
    var index = 0
    var finished = false

    init(wv: WKWebView) {
        self.wv = wv
        super.init()
    }

    func userContentController(_ u: WKUserContentController, didReceive m: WKScriptMessage) {
        console.append(String(describing: m.body))
    }

    func webView(_ w: WKWebView, didFinish n: WKNavigation!) {
        // Let fonts, CSS and the first paint settle before measuring anything.
        DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(waitMS)) { self.measure() }
    }

    func webView(_ w: WKWebView, didFail n: WKNavigation!, withError e: Error) { fail("\(e.localizedDescription)") }
    func webView(_ w: WKWebView, didFailProvisionalNavigation n: WKNavigation!, withError e: Error) { fail("\(e.localizedDescription)") }

    func fail(_ message: String) {
        errors.append(message)
        writeManifest()
        exit(2)
    }

    func measure() {
        let metaJS = """
        JSON.stringify({
          title: document.title,
          w: Math.max(document.documentElement.scrollWidth, window.innerWidth),
          h: Math.max(document.documentElement.scrollHeight, window.innerHeight),
          imgs: Array.from(document.images).map(function (i) {
            return { src: i.currentSrc || i.src, ok: i.complete && i.naturalWidth > 0 };
          })
        })
        """
        let selJS: String
        if selector.isEmpty {
            selJS = "null"
        } else {
            // The selector arrives base64-encoded so quotes and backslashes in it
            // cannot break out of the injected script.
            let encoded = Data(selector.utf8).base64EncodedString()
            selJS = """
            (function () {
              var sel = decodeURIComponent(escape(atob('\(encoded)')));
              return JSON.stringify(Array.from(document.querySelectorAll(sel)).map(function (e) {
                var r = e.getBoundingClientRect();
                return { x: r.x + window.scrollX, y: r.y + window.scrollY, w: r.width, h: r.height };
              }).filter(function (r) { return r.w > 1 && r.h > 1; }));
            })()
            """
        }

        wv.evaluateJavaScript(metaJS) { meta, err in
            if let err = err { self.errors.append("measure: \(err.localizedDescription)"); self.writeManifest(); exit(3) }
            if let raw = meta as? String, let data = raw.data(using: .utf8),
               let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
                self.title = obj["title"] as? String ?? ""
                self.scrollW = obj["w"] as? Int ?? Int(viewW)
                self.scrollH = obj["h"] as? Int ?? Int(viewH)
                if let imgs = obj["imgs"] as? [[String: Any]] {
                    self.images = imgs.map { ImageInfo(src: $0["src"] as? String ?? "", ok: $0["ok"] as? Bool ?? false) }
                }
            }
            self.wv.evaluateJavaScript(selJS) { boxes, err2 in
                if let err2 = err2 { self.errors.append("selector: \(err2.localizedDescription)"); self.writeManifest(); exit(3) }
                self.plan(boxes: boxes as? String)
                self.dumpDOM()
            }
        }
    }

    // dumpDOM records the post-JS DOM next to the tiles: a later step can reason
    // about structure without paying for another render.
    func dumpDOM() {
        wv.evaluateJavaScript("document.documentElement.outerHTML") { dom, _ in
            if let html = dom as? String {
                try? html.write(to: outDir.appendingPathComponent("dom.html"), atomically: true, encoding: .utf8)
            }
            self.writeConsole()
            self.capture()
        }
    }

    func writeConsole() {
        let text = console.isEmpty ? "" : console.joined(separator: "\n") + "\n"
        try? text.write(to: outDir.appendingPathComponent("console.log"), atomically: true, encoding: .utf8)
    }

    func plan(boxes: String?) {
        if selector.isEmpty {
            // Viewport tiles at fixed page offsets. Never one full-page image:
            // providers downscale a tall capture into an unreadable strip.
            var y = 0
            while y < max(scrollH, Int(viewH)) && rects.count < maxTiles {
                rects.append((0, CGFloat(y), viewW, viewH))
                y += Int(viewH)
            }
            return
        }
        guard let boxes = boxes, let data = boxes.data(using: .utf8),
              let list = try? JSONSerialization.jsonObject(with: data) as? [[String: Any]] else {
            return
        }
        for b in list {
            if rects.count >= maxTiles { break }
            let x = CGFloat((b["x"] as? NSNumber)?.doubleValue ?? 0)
            let y = CGFloat((b["y"] as? NSNumber)?.doubleValue ?? 0)
            let w = CGFloat((b["w"] as? NSNumber)?.doubleValue ?? 0)
            let h = CGFloat((b["h"] as? NSNumber)?.doubleValue ?? 0)
            rects.append((x, y, min(w, viewW), min(max(h, 1), viewH * 2)))
        }
    }

    func capture() {
        guard index < rects.count else {
            writeManifest()
            exit(errors.isEmpty ? 0 : 2)
        }
        let (boxX, boxY, boxW, boxH) = rects[index]
        let tileIndex = index
        index += 1

        // Scroll just far enough that the target sits at the top-left of the
        // viewport, clamped to the real scroll range (a box near the bottom of a
        // page cannot be scrolled to y=0). The rect is then viewport-relative.
        let maxScroll = max(0, CGFloat(scrollH) - viewH)
        let scrollTo = min(max(0, boxY), maxScroll)
        let scrollJS = "window.scrollTo(\(Int(boxX)), \(Int(scrollTo))); JSON.stringify([window.scrollX, window.scrollY])"
        wv.evaluateJavaScript(scrollJS) { pos, _ in
            var scrollX = CGFloat(0), scrollY = scrollTo
            if let raw = pos as? String, let data = raw.data(using: .utf8),
               let pair = try? JSONSerialization.jsonObject(with: data) as? [NSNumber], pair.count == 2 {
                scrollX = CGFloat(pair[0].doubleValue)
                scrollY = CGFloat(pair[1].doubleValue)
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(120)) {
                let rect = CGRect(
                    x: max(0, boxX - scrollX),
                    y: max(0, boxY - scrollY),
                    width: min(boxW, viewW),
                    height: min(boxH, viewH)
                )
                let name = String(format: "screenshot-%02d.png", tileIndex + 1)
                let conf = WKSnapshotConfiguration()
                conf.rect = rect
                self.wv.takeSnapshot(with: conf) { image, err in
                    guard let image = image, let png = Self.png1x(image, width: rect.width) else {
                        self.errors.append("snapshot \(name): \(err?.localizedDescription ?? "no image")")
                        self.capture()
                        return
                    }
                    do {
                        try png.write(to: outDir.appendingPathComponent(name))
                        self.tiles.append(Tile(
                            file: name,
                            x: Int(boxX),
                            y: Int(boxY),
                            width: Int(rect.width),
                            height: Int(rect.height)
                        ))
                    } catch {
                        self.errors.append("write \(name): \(error.localizedDescription)")
                    }
                    self.capture()
                }
            }
        }
    }

    // png1x rasterizes the snapshot at exactly `width` pixels. takeSnapshot
    // honours the display's backing scale, so a Retina screen returns 2x pixels
    // (4x the tokens per tile) and WKSnapshotConfiguration.snapshotWidth does not
    // reliably override it. Downscaling here keeps every tile viewport-sized.
    static func png1x(_ image: NSImage, width: CGFloat) -> Data? {
        let targetW = max(1, Int(width.rounded()))
        let aspect = image.size.height / max(image.size.width, 1)
        let targetH = max(1, Int((CGFloat(targetW) * aspect).rounded()))
        guard let rep = NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: targetW, pixelsHigh: targetH,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0
        ) else { return nil }
        rep.size = NSSize(width: targetW, height: targetH)
        NSGraphicsContext.saveGraphicsState()
        defer { NSGraphicsContext.restoreGraphicsState() }
        guard let ctx = NSGraphicsContext(bitmapImageRep: rep) else { return nil }
        NSGraphicsContext.current = ctx
        ctx.imageInterpolation = .high
        image.draw(in: NSRect(x: 0, y: 0, width: targetW, height: targetH),
                   from: .zero, operation: .copy, fraction: 1)
        return rep.representation(using: .png, properties: [:])
    }

    func writeManifest() {
        if finished { return }
        finished = true
        let manifest = Manifest(
            title: title,
            url: urlString,
            scrollWidth: scrollW,
            scrollHeight: scrollH,
            viewportWidth: Int(viewW),
            viewportHeight: Int(viewH),
            tiles: tiles,
            console: console,
            images: images,
            errors: errors
        )
        let enc = JSONEncoder()
        enc.outputFormatting = [.prettyPrinted]
        if let data = try? enc.encode(manifest) {
            try? data.write(to: outDir.appendingPathComponent("manifest.json"))
        }
    }
}

let app = NSApplication.shared
// .prohibited keeps the render off the Dock and out of the user's focus; the
// view still needs a window to composite, so one borderless window is created
// and never ordered on screen.
app.setActivationPolicy(.prohibited)

let config = WKWebViewConfiguration()
let controller = WKUserContentController()
config.userContentController = controller

let hook = """
(function () {
  var post = function (kind, args) {
    try {
      var text = Array.prototype.map.call(args, function (a) {
        return typeof a === 'object' ? JSON.stringify(a) : String(a);
      }).join(' ');
      window.webkit.messageHandlers.toroid.postMessage(kind + ': ' + text);
    } catch (e) {}
  };
  var ce = console.error, cw = console.warn;
  console.error = function () { post('error', arguments); ce.apply(console, arguments); };
  console.warn = function () { post('warn', arguments); cw.apply(console, arguments); };
  window.addEventListener('error', function (e) {
    post('uncaught', [e.message + ' @ ' + (e.filename || '') + ':' + (e.lineno || 0)]);
  }, true);
  window.addEventListener('unhandledrejection', function (e) { post('unhandledrejection', [String(e.reason)]); });
})();
"""
controller.addUserScript(WKUserScript(source: hook, injectionTime: .atDocumentStart, forMainFrameOnly: false))

let webView = WKWebView(frame: NSRect(x: 0, y: 0, width: viewW, height: viewH), configuration: config)
let window = NSWindow(contentRect: webView.frame, styleMask: [.borderless], backing: .buffered, defer: false)
window.contentView = webView

let renderer = Renderer(wv: webView)
controller.add(renderer, name: "toroid")
webView.navigationDelegate = renderer

guard let target = URL(string: urlString) else {
    FileHandle.standardError.write("bad url: \(urlString)\n".data(using: .utf8)!)
    exit(2)
}
if target.isFileURL {
    webView.loadFileURL(target, allowingReadAccessTo: target.deletingLastPathComponent())
} else {
    webView.load(URLRequest(url: target))
}

// Hard ceiling: a page that never fires didFinish must not hang the tool call.
DispatchQueue.main.asyncAfter(deadline: .now() + .seconds(25)) {
    renderer.errors.append("timed out after 25s")
    renderer.writeManifest()
    exit(4)
}

app.run()
