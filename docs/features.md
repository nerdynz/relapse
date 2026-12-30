# Relapse features

Relapse takes a screenshot every 30 seconds while you work, so you can scroll
back through your day. Mac only.

Each feature has a one-line blurb for the website and the details under it.
**New** means it isn't on [nerdy.co.nz/relapse](https://nerdy.co.nz/relapse)
yet.

---

## Existing features

### Scroll between the minutes

Drag along the timeline to go back to any point in your day.

- One screenshot every 30 seconds, shown on a timeline across the top of the window.
- Drag or scroll the timeline, or use the arrow keys: ← → for 30 seconds, ⇧← ⇧→ for 5 minutes.
- **Live** jumps to each new screenshot as it's taken.

### Easily swap between days

Pick a date and see what you were working on.

- Date picker in the title bar, or ↑ ↓ for the previous/next day.

### Keep track of your hours worked

Your total for the day, right in the title bar.

- Shows the time captured on the day you're viewing.

### See what you were doing at a glance

Apple Intelligence writes a short summary of each screenshot.

- Runs on your Mac using Apple's on-device model. Nothing is sent anywhere.
- Picks out the project, client and ticket/PR number when the window shows them.
- On/off in Settings.

### Copy text straight off a screenshot

Select and copy text from any screenshot.

- Text is read with Apple's Vision at full resolution, one display at a time.
- Drag to select, double-click for a word, triple-click for a line, then ⌘C.
- Zoom with the buttons, pinch, scroll, or double-click.

### Support for multiple screens

All displays are captured and shown side by side.

### Keeps private things private

Password managers, banking sites and any app you pick are blanked out before the screenshot is saved.

- Excluded apps and sites are covered with a solid colour before saving, and their text is never read.
- Password managers and macOS password prompts are excluded by default.
- Banking sites are excluded by default. You can add your own sites.
- You can choose the cover colour.
- Screenshots never leave your Mac.

### Knows which page you're on

Relapse can record the URL of the current browser tab, for better summaries.

- Off by default. You turn it on per browser and macOS asks for permission.
- Only reads the front tab, read-only, and skips private windows where the browser reports them.
- Strips everything after `?` or `#`, since that can include searches and login tokens.
- Works with Safari, Chrome, Brave, Edge, Vivaldi, Arc and others.

### Pause any time

Click the record button to pause. Click again to resume.

### Light or dark

Follows your system appearance.

### Set and forget

Keeps capturing from the menu bar with the window closed.

- Screenshots older than 30 days are deleted. Change this in Settings.
- If the screen hasn't changed, screenshots share one file, so idle time uses almost no space.

---

## New features

### Day at a Glance **New**

A summary of every 15 minutes of your day, in one list. Handy for timesheets.

- Each quarter hour (:00, :15, :30, :45) gets one entry: what you did, project, client, ticket and type of work.
- Built from the windows you had open, the text on screen, and what Apple Intelligence saw in the screenshots.
- Quarter hours are never merged, so a short task between longer ones still shows up.
- Shown in a side panel. Toggle with the title bar button or ⌘T.
- Runs on your Mac. Nothing is sent anywhere.

### Jump to the moment that matters **New**

Click an entry in Day at a Glance to jump to the screenshot that best represents it.

- Picks the window you used most, preferring one that mentions the entry's project or ticket, then the screenshot with the most text.
- The entry for the current screenshot is highlighted.

### Summaries that see the screenshot **New**

On macOS 27, Apple Intelligence looks at the screenshot itself, not just its text.

- Helps with design work, video calls, diagrams and other things without much text.
- Still a single on-device call per screenshot.

### Knows when you've walked away **New**

Relapse stops capturing when you're away from your Mac.

- Stops when the screen is locked, or after 5 minutes with no keyboard or mouse input.
- Keeps capturing if an app is keeping the display awake (videos, calls).
- Day at a Glance only counts time you were there, so 8 minutes in a quarter hour shows as 8m.

### Opens when you log in **New**

Turn on Open at login to start Relapse with your Mac.

- Off by default. Turn it on in Settings.
- Also listed in System Settings > General > Login Items.
