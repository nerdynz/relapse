# Architecture

Relapse is a single Go binary using [MyGo](https://mygo.dev) for native macOS
UI. It builds with cgo off. The macOS APIs Go can't reach directly live in
two Swift native modules under `modules/`.

Run it with `task dev`. Build for the App Store with `task appstore`.

## The capture loop

Every 30 seconds (`main.go`, gocron):

1. **Skip** if there's no Screen Recording permission, capturing is paused, or
   the user is away (`presence.go`: locked screen, or 5 min idle without an
   app keeping the display awake).
2. **Grab** all displays and stitch them together (`capture.go`
   `CaptureImage`), and list the windows on screen front to back
   (`GetScreenInfo`).
3. **Cover exclusions.** Every window goes into a `GlimpsePool` (`glimpse.go`)
   labelled by app name, or by site for browser windows on excluded domains
   (`domains.go` `excludedWindows`). `GreyOutFromLabels` paints over the
   excluded ones.
4. **Save** (`server.go` `saveImage`). If the screen hasn't changed, reuse the
   last file. Otherwise OCR the full-size image (`ocr.go` / `ocr_darwin.go`,
   Vision via purego), shrink it, and save it as webp in a per-day folder.
5. **Record** a `capture` row, with the front window title and URL if
   summaries are on (`summary.go` `frontWindow`, which asks the browser via
   `browsers.go`, or falls back to Accessibility).
6. **Wake** the summary loop.

`DeleteOldCaptures` runs hourly and deletes everything older than `KeepDays`.

## Summaries

`summary.go` `writeSummaries` is a background loop that runs while
summaries are on in Settings:

1. **Period summaries first** (`periods.go`). This handles the newest finished
   15 minute period without a summary, from the last hour only. It waits up
   to 5 min for that period's capture summaries, then builds one input from
   all its captures: windows sorted by time in front, de-duplicated OCR lines
   taken round-robin across captures, and image hints. That goes to
   `Model.SummarizePeriod` and is saved in `period_summary`.
2. **Then capture summaries.** The newest OCR'd capture without a summary goes
   to `Model.Summarize`, along with the screenshot on macOS 27, and is saved
   in `capture_summary`.
3. When there's nothing left to do, or the model isn't ready, it sleeps until
   woken or for 10 min. When macOS rate limits it, it backs off for 2 min.

The model is Apple's on-device Foundation Models, in
`modules/apple/swift/Sources/Apple/Apple.swift`. The prompts are there too.

## UI

- `mainui.go` is the main window: title bar, timeline, date, record and Live
  buttons, and the hours total.
- `viewer.go` is the screenshot view: zoom, pan, text selection and copy, and
  the summary overlay. `textlayout.go` turns OCR lines into selectable words.
- `glance.go` is the Day at a Glance panel (one row per period, never merged).
  Clicking a row jumps to `bestCapture`.
- `settings.go` is the settings store (JSON) and the Settings window.
  `domains.go`, `browsers.go` and `urlaccess.go` add their Settings sections
  and permission prompts.

## Native modules

`modules/apple` and `modules/applescript`. The Go interface is the contract,
in `apple.go` and `applescript.go`. The Swift implementation sits alongside
it. `*_native.go` and `*.mygo.swift` are generated, so don't edit them. Check
a module with `go tool mygo native check` from its folder.

- **apple:** `Focus` (front window and URL via Accessibility), `Presence`,
  `LoginItem` and `Model`.
- **applescript:** `Browsers` (reads the front tab's URL with Apple Events, only
  from browsers the user enabled).

## Storage

Everything lives in the XDG config dir under `relapse/`:

- `relapse.db` (SQLite) with these tables:
  - `capture`: one row per 30s slot, keyed by `bod` (start of day).
  - `app`: every app ever seen.
  - `capture_text`: OCR text.
  - `capture_summary`
  - `period_summary`
- `relapse-settings.json`
- `YYYY_Mon_DD/` folders of webp screenshots.
- `relapse-log.log`

The schema and migrations are in `main.go` `openDB`.

## Original code

The window covering in `glimpse.go` and `image_renderer.go` is from the
original 2021-2023 app. Most of the rest was rewritten in December 2026 when
the app moved to MyGo.
