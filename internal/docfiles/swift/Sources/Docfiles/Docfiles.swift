import Foundation
#if canImport(UIKit)
import UIKit
import UniformTypeIdentifiers
#endif

// package docfiles の iOS の実装。書類と素材を UIDocumentPicker でその場で開き（asCopy: false）、
// security-scoped なアクセスを始めて、パスとブックマークを Go に渡す。

#if os(iOS)

@MainActor func makePicker() throws -> any Picker { DocumentPicker() }

/// Swift 版 nanovid が宣言している書類の種類（パッケージ）。このアプリは Info.plist で import する。
private let projectType = UTType("com.hashrock.nanovid.project")
    ?? UTType(filenameExtension: "nanovid", conformingTo: .package) ?? .package

final class DocumentPicker: NSObject, Picker, UIDocumentPickerDelegate {
    /// アクセス中の場所（パスごと）。Release で終える。
    private var accessing: [String: URL] = [:]
    /// 出している選択画面と、その結果を渡す先。
    private var opening: [UIDocumentPickerViewController: ([URL]) -> Void] = [:]

    func `open`(win: UIViewController, exts: [String], folders: Bool, multiple: Bool,
                done: @escaping @Sendable ([Picked], String) -> Void) {
        let types: [UTType] = folders ? [.folder] : exts.map { ext in
            ext == "nanovid" ? projectType : (UTType(filenameExtension: ext) ?? .item)
        }
        let p = UIDocumentPickerViewController(forOpeningContentTypes: types.isEmpty ? [.item] : types, asCopy: false)
        p.allowsMultipleSelection = multiple
        p.delegate = self
        opening[p] = { [weak self] urls in
            guard let self else { return }
            var picked: [Picked] = []
            var failed = ""
            for u in urls {
                do {
                    picked.append(Picked(path: self.begin(u), bookmark: try Self.makeBookmark(u)))
                } catch {
                    failed = error.localizedDescription
                }
            }
            done(picked, picked.isEmpty ? failed : "")
        }
        present(p, from: win)
    }

    func export(win: UIViewController, path: String, done: @escaping @Sendable (String, String) -> Void) {
        let p = UIDocumentPickerViewController(forExporting: [URL(fileURLWithPath: path)], asCopy: false)
        p.delegate = self
        opening[p] = { urls in done(urls.first.map { $0.path(percentEncoded: false) } ?? "", "") }
        present(p, from: win)
    }

    func bookmark(path: String) throws -> Data {
        try Self.makeBookmark(URL(fileURLWithPath: path))
    }

    func resolve(bookmark: Data) throws -> Resolved {
        var stale = false
        guard let url = try? URL(resolvingBookmarkData: bookmark, options: [.withoutUI],
                                 relativeTo: nil, bookmarkDataIsStale: &stale) else {
            throw DocfilesError.stale
        }
        let path = begin(url)
        var fresh = Data()
        if stale, let b = try? Self.makeBookmark(url) { fresh = b }
        return Resolved(path: path, fresh: fresh)
    }

    func release(path: String) {
        accessing.removeValue(forKey: path)?.stopAccessingSecurityScopedResource()
    }

    // MARK: - UIDocumentPickerDelegate

    func documentPicker(_ p: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        opening.removeValue(forKey: p)?(urls)
    }

    func documentPickerWasCancelled(_ p: UIDocumentPickerViewController) {
        opening.removeValue(forKey: p)?([])
    }

    // MARK: -

    /// アクセスを始めて、Go に渡すパスを返す。同じ場所を 2 度始めたら、前のは終える。
    private func begin(_ url: URL) -> String {
        let path = url.path(percentEncoded: false)
        if url.startAccessingSecurityScopedResource() {
            accessing.updateValue(url, forKey: path)?.stopAccessingSecurityScopedResource()
        }
        return path
    }

    private static func makeBookmark(_ url: URL) throws -> Data {
        try url.bookmarkData(options: [], includingResourceValuesForKeys: nil, relativeTo: nil)
    }

    private func present(_ vc: UIViewController, from win: UIViewController) {
        var top = win
        while let p = top.presentedViewController, !p.isBeingDismissed { top = p }
        top.present(vc, animated: true)
    }
}

#else

func makePicker() throws -> any Picker { throw NativeError.unsupported }

#endif
