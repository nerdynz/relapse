# App Review notes for Relapse

Paste the text below into App Store Connect, under App Review Information > Notes.

---

**What Relapse is.** Relapse is a private screen history for the Mac. It takes a
screenshot every 30 seconds so the user can scroll back through their day, and
can read the text in each capture and summarise what they worked on, for
timesheets. Everything is kept on the user's Mac. Relapse has no server, no
account and no network access, and the app is sandboxed without the network
entitlement.

**Permissions it asks for, and why.**

- *Screen Recording*: the one thing the app is for. macOS asks the user the
  first time. Relapse uses ScreenCaptureKit and shows its own banner if the
  permission is off.
- *Automation (Apple Events), to web browsers only*: described below. This is
  the one request we want to be fully open about.

**Why we use `com.apple.security.temporary-exception.apple-events`.**

Summaries are useful only if they say what the user was working on. For a
browser, the window title is often not enough: the address of the page tells
a timesheet whether the time was spent on a client's staging site, an issue
tracker or a video. A sandboxed app has no other way to read the address of
another app's front tab: the Accessibility API is not available to it, and
browsers expose the address only through their scripting dictionaries.

What Relapse does with it, and what it does not:

1. **Off by default, one browser at a time.** In Settings > Browser web
   addresses the user turns on each browser separately. Until they do, Relapse
   sends no Apple Event to any browser.
2. **Only when that browser is the app in front** at the moment of a
   capture, and only to ask for the web address and title of its active tab.
3. **Read only.** It never opens, changes, navigates, closes or controls
   anything, and it does not read page contents, history, bookmarks, cookies
   or other tabs.
4. **Private windows are skipped** wherever the browser tells us a window is
   private.
5. **The address is kept without its query or fragment**, on the Mac only.
6. **The user sees what is read.** Settings shows the last address read and
   when, and macOS asks the user to allow Relapse to control each browser, the
   first time. The user can turn it off, or revoke it in System Settings >
   Privacy & Security > Automation.
7. **The exception names only browsers**, by bundle ID, all of them
   web browsers: Safari and Safari Technology Preview; Chrome (stable, beta,
   dev, canary) and Chromium; Brave (stable, beta, nightly); Edge (stable,
   beta, dev, canary); Vivaldi (stable, snapshot); Opera, Opera GX and Opera
   Developer; Arc; and com.pauldavis.crest. The full list is in the
   entitlements file. It names no other app: not Finder, Terminal or System
   Events, and no app that could be told to run other commands.

If this exception cannot be approved, we will gladly ship without it: the
rest of Relapse works without browser addresses, and uses the window title
from ScreenCaptureKit. Please tell us, and we will resubmit with the Apple
Events entitlements removed.

**Open at login.** Off by default. The user turns it on in Settings > General
> Open at login, which registers the app with `SMAppService.mainApp`; it then
shows in System Settings > General > Login Items, where it can be turned off.

**To test.** Grant Screen Recording when asked, and relaunch the app as macOS
says. Captures appear in the main window from the first 30 seconds. To see the
browser feature: Settings (Cmd+,) > turn on "Read web addresses from Safari",
allow it when macOS asks, put Safari in front, wait for a capture, and see
"Last read" in Settings.
