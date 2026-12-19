# A Crash Report Attached To A Bug Report (B18–B20)

Status: design approved on 2026-12-16, built on 2026-12-19. Backlog: B18, B19 and B20 in the [MVP checklist](../../product/mvp-implementation-checklist.md) (FR-07, [analytics and crash reporting](../../product/analytics-and-crash-reporting.md)). No new screen: a button and a preview in the existing Report a Bug sheet, and a dialog for a link the browser did not open.

## What Exists

Built on 2026-10-22 and kept: the toolbar's GitHub button (`ProjectLink` in `DesktopViews.swift`, "Open Runnir on GitHub"), Report a Bug in the sidebar (`BugReport.swift`), which shows the environment lines (app, Core and macOS versions, architecture), says that the details travel in the page's address and that the issue and the GitHub name become public, and opens `issues/new` with the title and body of `.github/ISSUE_TEMPLATE/bug_report.md` built with `URLComponents`; Copy Details; the project link in Settings › About.

Missing from FR-07: a crash report in the bug report (B20), a fallback when the browser does not open a link (B18, B19), a bound on the address's length, and tests of its encoding.

## Attaching A Crash Report

The Report a Bug sheet gets **Attach a Crash Report…** next to Copy Details. It opens `NSOpenPanel` in `~/Library/Logs/DiagnosticReports`, one file, type `.ips`. Runnir is not sandboxed (ADR 0005), so the chosen file is read without a new entitlement. Runnir never lists or reads that folder itself.

The file is read once into memory; nothing is saved, copied or kept after the sheet closes. A summary built from it is shown below the environment lines, in a monospaced block that can be selected, with **Remove**. With a summary, the body gets the template's section:

````
## Optional Sanitized Diagnostic Summary

```text
<the summary>
```
````

Without one the body is as today, and the section is left out as now.

## The Summary

`CrashSummary.make(from: Data) throws -> CrashSummary` reads an `.ips` file: a first line of JSON (the header) and the rest of the file as one JSON object (the report). It builds a new text from these fields only:

| Line | Source |
| --- | --- |
| Process | The header's `bundleID` or the report's `procName`. Accepted: `com.runnir.app`, `com.runnir.app.dev`, `com.runnir.app.local`, and the processes `runnir-core` and `RunnirKeychain`. Any other process is refused |
| Version | `bundleInfo.CFBundleShortVersionString` and `CFBundleVersion`, or the header's `app_version` and `build_version` |
| macOS | The major and minor version from `osVersion.train` or the header's `os_version`, and `cpuType` (`ARM-64` → arm64, `X86-64` → x86_64) |
| Exception | `exception.type` and `exception.signal`, each only when it matches `^[A-Z][A-Z0-9_]{1,40}$` |
| Frames | Up to 20 frames of the thread `faultingThread` names. A frame whose image is a Runnir image is `<image name> + 0x<imageOffset hex>`, with ` <symbol>` when the frame has one; any other frame is `(other module)`, and runs of them are folded into `(N frames in other modules)` |
| Images | `<name> <uuid>` for each Runnir image used by those frames, for dSYMs |

A Runnir image is one in `usedImages` whose `name` is `Runnir`, `Runnir Dev`, `Runnir Local`, `runnir-core` or `RunnirKeychain`, or whose `CFBundleIdentifier` starts with `com.runnir.`. Only the name is read, never the path.

Never in the summary: paths (`procPath`, image paths), registers, addresses and exception codes (`codes`, `subtype`), `asi` and every message of the exception or termination, `termination`, environment, arguments, other modules' names, `incident_id`, `crashReporterKey`, times, and every field not listed above.

### Refusals

Each refusal is one line in the sheet, and nothing is attached; Runnir never falls back to the raw report:

- larger than 2 MiB: "This file is too large to be a crash report.";
- the header or the report is not JSON, or a needed field is missing: "Runnir cannot read this crash report.";
- the header's `bug_type` is not `309`: "This file is not a crash report.";
- another process: "This crash report is from another app.";
- the summary check below fails: "This crash report holds text Runnir will not share."

### Summary Check

Before it is shown, the finished text is checked, and fails on `/Users/`, `/private/`, `/Volumes/`, `~/`, `://`, an email address, `ghp_`, `gho_`, `ghs_`, `github_pat_`, or a control character other than a newline. The fields are already from a fixed list; the check guards symbols and future fields.

## Links The Browser Did Not Open

- The toolbar's GitHub button opens the link with `openURL`'s completion. When it is not accepted, Runnir's dialog says "Runnir could not open your browser." with **Copy Link** and Close.
- In the Report a Bug sheet the button is **Open Draft on GitHub**. When the link is not accepted the sheet stays open with "Runnir could not open your browser. Copy the report and paste it into a new issue on GitHub." and **Copy Report**, which copies the title and body.
- When the address is longer than 8,000 characters, Open Draft on GitHub is disabled; the sheet says the report is too long for a link and offers Copy Report and **Open Empty Issue**, which opens `issues/new` with the title only.

A draft opened in the browser is a draft: no text says an issue was created.

The address encodes "+" as `%2B`: `URLComponents` leaves it as it is in a query, and GitHub reads it as a space.

## Code

Swift only; no Core, proto or analytics change (Report a Bug is already counted as an overlay).

- `Features/Desktop/CrashSummary.swift`: `CrashSummary` (the lines and `text`), `CrashSummary.Failure` (the refusals), `make(from:)`, the check.
- `Features/Desktop/BugReport.swift`: `BugReportDraft` gets `crashSummary: CrashSummary?`, `body` with the section, `copyText`, `urlIsTooLong`; the sheet gets the attach button, the preview, Remove and the fallbacks.
- `ProjectLink` uses `openURL` with its completion and the dialog.

## Tests

- `CrashSummaryTests` with synthetic `.ips` files in the test target: the app, Runnir Dev and `runnir-core` accepted with the expected text; another app, `bug_type` 288, broken JSON, a header without a report, 2 MiB and one byte refused with their failures; synthetic secrets, a home path and an email in `asi`, the exception's message, `procPath` and image paths never in the text; a frame symbol holding `/Users/` refuses the summary; frames of other modules folded; at most 20 frames.
- `BugReportDraftTests`: the body with and without a summary; Unicode and `&`, `#`, `+` in the body decoded back from the URL unchanged; the 8,000-character bound.
- `DropdownTests` keeps passing: the dialog is Runnir's own.

## Not In This Change

Finding crash reports without the user choosing one, a notice after Runnir quit unexpectedly, crashes of the Go Core that leave no `.ips` (a panic on stderr), keeping summaries between sheets, and sending anything other than through the browser.
