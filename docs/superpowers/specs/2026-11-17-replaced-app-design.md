# Runnir Replaced On Disk While It Runs (B51)

Status: design approved on 2026-11-17 on branch dilbarov/b51-replaced-app; not built yet. Backlog: B51 in the [MVP checklist](../../product/mvp-implementation-checklist.md) (F6 hardening). No new screen: a message in the Workspace Manager with a Quit and Reopen button, and a refusal text for MCP clients.

## Problem

A running Runnir whose app on disk is replaced keeps running the old code. It happens when Runnir Dev is rebuilt into the DerivedData folder it runs from, or when a new copy is dragged into Applications over a running one (both seen on 2026-11-08). Runnir is not sandboxed, so it still reads files, but macOS refuses security-scoped bookmarks to a process whose code no longer matches its bundle: Import and Locate cannot make a folder's bookmark, and opening a registered workspace may not resolve its saved one.

Every message then points the wrong way:

- Import and Locate fall into a generic catch: "The repository could not be opened. Check folder access or choose Locate to grant access again." Locate fails the same way.
- Opening a registered workspace says Runnir has no access to its folder anymore and offers Locate.
- An MCP client is told that the folder needs access again and to choose Locate.
- A failed Import or Locate sets the Workspace Manager's notice without bringing the Manager forward, so Locate pressed in a workspace window shows nothing.

Only quitting and opening Runnir again helps.

## Detecting It

Runnir checks its own process against the app on disk: `SecCodeCopySelf`, then `SecCodeCheckValidity` with no requirement. This dynamic validation compares the code directory hash the kernel holds for the process with the hash of the executable now at its path, and returns `errSecCSStaticCodeChanged` (-67034) when they differ.

Checked on 2026-11-17 with a small ad hoc signed app: success before the change, -67034 once another build was moved to its path, success after the app was only moved to another folder. For a deleted app `SecCodeCopySelf` itself fails (100002, ENOENT).

Only -67034 counts as replaced. A deleted app, an unsigned build or any other failure counts as not replaced, and the messages stay as they are today. The check runs only after something failed: never at launch, on activation or on a timer.

## Decisions

| Question | Decision |
| --- | --- |
| When Runnir checks | After Import or Locate failed (except a folder that is not a Git working tree and the window limit), after a registered workspace could not be opened, and through that, for an MCP client whose workspace could not be opened. A new process matches its disk, so restoring windows at launch is unchanged |
| What a replaced app says | "Runnir was replaced on disk while it was running, and macOS no longer lets this copy open folders. Quit Runnir and open it again." in the Workspace Manager's notice, with a Quit and Reopen button and no Locate button |
| A bookmark refused while the code matches | "macOS did not let Runnir keep access to this folder: \<reason\>", the reason being the error's localized description. Told apart from a folder that cannot be read, which keeps today's text |
| Other failures | As today: not a Git working tree, the window limit, today's generic text for a folder that cannot be read or a session that cannot be saved, the Locate notice for a workspace that cannot be opened |
| Seeing the message | Every failed Import or Locate brings the Workspace Manager forward, as a failed open already does |
| Quit and Reopen | Quits as ⌘Q does: unsaved workflow edits and running local runs are asked about first. Once quitting goes ahead, a waiting process opens the app at the same path when this process has ended, the same process Update uses since B50. A cancelled quit changes nothing and the notice stays |
| MCP | A client whose workspace could not be opened because Runnir was replaced is told: "Runnir was replaced on disk while it was running and cannot open folders until it is opened again. Quit and open Runnir, then try again." |
| Not done | A check when Runnir becomes active, or a banner before anything fails; detecting a deleted app (Quit and Reopen could not open it again); the same message for Keychain or Core failures |

## Code

No new files: the Xcode project lists its sources by hand.

`App/Desktop/RepositoryAccess.swift`:

- `RunningCode.replacedOnDisk() -> Bool`: true only when `SecCodeCheckValidity` on `SecCodeCopySelf` returns `errSecCSStaticCodeChanged`.

`Features/Updates/UpdateInstaller.swift`:

- `AppRelaunch.afterExit(bundleURL:) throws`: the `/bin/sh` loop that waits for this process to end, then runs `/usr/bin/open` on the bundle, moved out of `BundleUpdateInstaller.relaunchAfterExit()`, which now calls it.

`DesktopCoordinator`:

- `Notice` gets `var reopens = false`. New constants `replacedOnDiskMessage` and `replacedOnDiskRefusal`.
- `init` takes `makeBookmark: (URL) throws -> Data`, by default the security-scoped, read-only bookmark it makes today, and `codeReplacedOnDisk: () -> Bool`, by default `RunningCode.replacedOnDisk`.
- `register(selected:relinkID:reuseWindowID:)` is no longer private, so tests reach it the way the open panel does. An error from `makeBookmark` is wrapped in `FolderBookmarkRefused`. The generic catch shows the replaced notice when `codeReplacedOnDisk()` is true, otherwise the bookmark message for `FolderBookmarkRefused`, otherwise today's text. Every failure calls `revealNotice`.
- `openRegistered`: when the grant fails and `codeReplacedOnDisk()` is true, the replaced notice replaces the Locate notice.
- `mcpContext`: when opening failed and the notice reopens, the refusal is `replacedOnDiskRefusal`.
- `quitAndReopen()` sets `reopensAfterQuit` and calls `quitApp`, by default `NSApp.terminate(nil)`. `quitWasCancelled()` clears the flag. `reopenAfterQuitIfAsked()` calls `relaunchAfterExit`, by default `AppRelaunch.afterExit(bundleURL: Bundle.main.bundleURL)`, when the flag is set.
- `AppDelegate`: its `quitCancelled()` calls `desktop.quitWasCancelled()`; `applicationWillTerminate` calls `desktop.reopenAfterQuitIfAsked()` after `finishOnQuit()`.

`Features/Desktop/DesktopViews.swift`: the Workspace Manager's notice shows a Quit and Reopen button when `notice.reopens`.

## Tests

In `DesktopStateTests`, with the test store, grants and windows, a folder with a `.git` marker, a bookmark maker that refuses and a code check that answers either way:

- Import with a refused bookmark and replaced code: the replaced notice with `reopens` and no Locate, the Manager revealed, nothing registered.
- The same with unchanged code: the bookmark message with the reason, not the folder access text.
- Locate with a refused bookmark and replaced code: the replaced notice, the workspace keeps its saved bookmark.
- A folder that is not a Git working tree still says so, whatever the code check answers.
- Opening a registered workspace whose grant fails with replaced code: the replaced notice, no Locate. The existing test keeps the Locate notice for unchanged code.
- MCP: the refusal for a replaced app.
- Quit and Reopen: `quitApp` is called once; after a cancelled quit, terminating does not reopen; otherwise it reopens once; terminating without Quit and Reopen does not reopen.
- `RunningCode.replacedOnDisk()` is false in the test host.

The update tests keep passing with `relaunchAfterExit` going through `AppRelaunch`.

## Checked By Hand

Runnir Dev built into its own DerivedData folder, not the one of the Runnir Dev in use, signed with `scripts/sign-dev-build.sh` and opened, then built again into the same folder while it runs:

1. Import shows the replaced notice. Locate pressed in a workspace window brings the Manager forward with it.
2. Opening a registered workspace from the Manager: the replaced notice when resolving its saved bookmark fails; whether it fails is noted either way.
3. Quit and Reopen quits, the new build opens, and Import works.
4. With an unsaved workflow edit, Quit and Reopen asks first; Cancel leaves Runnir open with the notice.
