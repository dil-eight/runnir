import CryptoKit
import Foundation
import Darwin
import Security

/// SHA-256 of a file's bytes, as the Core compares them before saving.
enum WorkflowDigest {
    static func sha256(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }

    static func sha256(_ text: String) -> String { sha256(Data(text.utf8)) }
}

enum RepositoryAccessError: Error {
    case notRepository
    case unavailable
    case notFound
    case outsideRepository
    case tooLarge
}

/// Whether this process still runs the app on disk (B51). macOS refuses
/// folder bookmarks to a process whose app was replaced while it runs: a
/// rebuild into the folder Runnir Dev runs from, or a new copy in
/// Applications.
enum RunningCode {
    /// True when the app on disk is no longer the code this process runs.
    /// A deleted app, an unsigned build or any other failure counts as not
    /// replaced.
    static func replacedOnDisk() -> Bool {
        var code: SecCode?
        guard SecCodeCopySelf([], &code) == errSecSuccess, let code else { return false }
        return SecCodeCheckValidity(code, [], nil) == errSecCSStaticCodeChanged
    }
}

struct LocalWorkflowFile: Identifiable, Equatable, Sendable {
    var id: String { relativePath }
    let relativePath: String
    var name: String { URL(fileURLWithPath: relativePath).lastPathComponent }
}

struct RepositoryReader: Sendable {
    let root: URL
    private let directory: RepositoryDirectory

    init(root: URL) throws {
        self.root = root.standardizedFileURL
        let descriptor = Darwin.open(self.root.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard descriptor >= 0 else { throw RepositoryAccessError.unavailable }
        directory = RepositoryDirectory(descriptor)
    }

    static func canonicalRepository(_ url: URL) throws -> URL {
        let root = url.standardizedFileURL.resolvingSymlinksInPath()
        let values = try root.resourceValues(forKeys: [.isDirectoryKey, .isReadableKey])
        guard values.isDirectory == true, values.isReadable == true else { throw RepositoryAccessError.unavailable }
        // A worktree .git file is a marker only; never follow its external gitdir.
        let marker = root.appendingPathComponent(".git")
        var metadata = stat()
        guard lstat(marker.path, &metadata) == 0,
              [S_IFDIR, S_IFREG].contains(metadata.st_mode & S_IFMT) else { throw RepositoryAccessError.notRepository }
        return root
    }

    func workflows() throws -> [LocalWorkflowFile] {
        let descriptor: Int32
        do { descriptor = try openRelative(".github/workflows", flags: O_RDONLY | O_DIRECTORY) }
        catch RepositoryAccessError.notFound { return [] }
        guard let stream = fdopendir(descriptor) else {
            Darwin.close(descriptor)
            throw RepositoryAccessError.unavailable
        }
        defer { closedir(stream) }
        var files: [LocalWorkflowFile] = []
        var count = 0
        while true {
            errno = 0
            guard let entry = readdir(stream) else {
                guard errno == 0 else { throw RepositoryAccessError.unavailable }
                break
            }
            let name = withUnsafePointer(to: &entry.pointee.d_name) {
                $0.withMemoryRebound(to: CChar.self, capacity: Int(MAXNAMLEN) + 1) { String(cString: $0) }
            }
            guard !name.hasPrefix(".") else { continue }
            count += 1
            guard count <= 1000 else { throw RepositoryAccessError.tooLarge }
            guard ["yml", "yaml"].contains(URL(fileURLWithPath: name).pathExtension.lowercased()) else { continue }
            var metadata = stat()
            guard fstatat(descriptor, name, &metadata, AT_SYMLINK_NOFOLLOW) == 0,
                  metadata.st_mode & S_IFMT == S_IFREG else { throw RepositoryAccessError.outsideRepository }
            files.append(LocalWorkflowFile(relativePath: ".github/workflows/" + name))
        }
        return files.sorted { $0.relativePath < $1.relativePath }
    }

    /// The file's text and the SHA-256 of its bytes.
    func loadSource(for file: LocalWorkflowFile) throws -> (text: String, sha256: String) {
        let data = try sourceData(for: file)
        guard let text = String(data: data, encoding: .utf8) else { throw RepositoryAccessError.tooLarge }
        return (text, WorkflowDigest.sha256(data))
    }

    /// Whether the user may write the file; a read-only file opens read-only.
    func isWritable(_ file: LocalWorkflowFile) -> Bool {
        guard let descriptor = try? openRelative(file.relativePath, flags: O_RDONLY | O_NONBLOCK) else { return false }
        defer { Darwin.close(descriptor) }
        var metadata = stat()
        guard fstat(descriptor, &metadata) == 0 else { return false }
        if metadata.st_uid == getuid() { return metadata.st_mode & S_IWUSR != 0 }
        return metadata.st_mode & (S_IWGRP | S_IWOTH) != 0
    }

    func source(for file: LocalWorkflowFile) throws -> String {
        try loadSource(for: file).text
    }

    private func sourceData(for file: LocalWorkflowFile) throws -> Data {
        let descriptor = try openRelative(file.relativePath, flags: O_RDONLY | O_NONBLOCK)
        let handle = FileHandle(fileDescriptor: descriptor, closeOnDealloc: true)
        defer { try? handle.close() }
        var metadata = stat()
        guard fstat(descriptor, &metadata) == 0, metadata.st_mode & S_IFMT == S_IFREG else {
            throw RepositoryAccessError.unavailable
        }
        guard metadata.st_size >= 0, metadata.st_size <= 512 * 1024 else { throw RepositoryAccessError.tooLarge }
        let data = try handle.read(upToCount: 512 * 1024 + 1) ?? Data()
        guard data.count <= 512 * 1024 else { throw RepositoryAccessError.tooLarge }
        return data
    }

    private func components(_ path: String) throws -> [String] {
        let parts = path.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        guard !parts.isEmpty, parts.allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." && !$0.utf8.contains(0) }) else {
            throw RepositoryAccessError.outsideRepository
        }
        return parts
    }

    private func openRelative(_ path: String, flags: Int32) throws -> Int32 {
        let parts = try components(path)
        var current = directory.descriptor
        defer { if current != directory.descriptor { Darwin.close(current) } }
        for (index, part) in parts.enumerated() {
            let isLast = index == parts.count - 1
            let next = openat(current, part, (isLast ? flags : O_RDONLY | O_DIRECTORY) | O_NOFOLLOW | O_CLOEXEC)
            guard next >= 0 else {
                if errno == ENOENT { throw RepositoryAccessError.notFound }
                if errno == ELOOP { throw RepositoryAccessError.outsideRepository }
                throw RepositoryAccessError.unavailable
            }
            if isLast { return next }
            if current != directory.descriptor { Darwin.close(current) }
            current = next
        }
        throw RepositoryAccessError.unavailable
    }
}

private final class RepositoryDirectory: @unchecked Sendable {
    let descriptor: Int32
    init(_ descriptor: Int32) { self.descriptor = descriptor }
    deinit { Darwin.close(descriptor) }
}

@MainActor
protocol RepositoryGranting: AnyObject {
    var url: URL { get }
    var reader: RepositoryReader { get }
    /// A new bookmark when the saved one was stale; the caller saves it.
    var refreshedBookmark: Data? { get }
    func stop()
}

extension RepositoryGranting {
    var refreshedBookmark: Data? { nil }
}

@MainActor
final class RepositoryGrant: RepositoryGranting {
    let url: URL
    let reader: RepositoryReader
    private(set) var refreshedBookmark: Data?
    private let scopedURL: URL
    private var scoped: Bool

    /// A stale bookmark (after a move, rename or system update) still
    /// resolves; it is used and replaced with a fresh one, as Apple advises,
    /// instead of sending the user to Locate.
    init(record: WorkspaceRecord) throws {
        var stale = false
        let resolved = try URL(resolvingBookmarkData: record.bookmark, options: [.withSecurityScope, .withoutUI],
                               relativeTo: nil, bookmarkDataIsStale: &stale)
        scopedURL = resolved
        scoped = resolved.startAccessingSecurityScopedResource()
        do {
            url = try RepositoryReader.canonicalRepository(resolved)
            reader = try RepositoryReader(root: url)
        } catch {
            if scoped { resolved.stopAccessingSecurityScopedResource() }
            throw error
        }
        if stale {
            refreshedBookmark = try? resolved.bookmarkData(options: [.withSecurityScope, .securityScopeAllowOnlyReadAccess],
                                                           includingResourceValuesForKeys: nil, relativeTo: nil)
        }
    }

    func stop() {
        if scoped { scopedURL.stopAccessingSecurityScopedResource(); scoped = false }
    }
}
