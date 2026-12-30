![Keeping track of your day just became a cinch](docs/relapse-github.png)

# Relapse

Keeping track of your day just became a cinch

![Relapse Example](docs/HeroImage.jpg)

Relapse takes a screen shot of your desktop every minute and allows you to scroll back and forth between your day. 

![How many hours you where active](docs/HoursWorked.jpg)

Works across multiple screens

![Relapse example](docs/MultiscreenSupport.jpg)


Mac OSX only

Built with Go and [MyGo](https://mygo.run): the windows are native UI that MyGo
draws on the GPU, and screenshots are taken with ScreenCaptureKit through its
[screen capture plugin](https://mygo.run/docs/plugins/screencapture).

```sh
task dev     # or: go tool mygo dev
task run     # go run . : captures with the terminal's Screen Recording permission
task build   # Relapse.app and a disk image in dist/
```


> :warning: **NO IMAGES EVER LEAVE YOUR PC**: Your privacy is valuable. Protect it


## Browser web addresses (AppleScript)

For timesheet entries Relapse can ask your browser for the address of the tab
you are looking at. It is **off** until you turn it on, browser by browser, in
Settings > Browser web addresses, and macOS asks you first (System Settings >
Privacy & Security > Automation, where you can take it back at any time).

When a browser is turned on, Relapse only:

- asks it when it is the app in front and a capture is taken: never a browser
  in the background, and it never opens or changes one;
- reads the address and title of the active tab of the front window, with a
  read-only AppleScript (`modules/applescript`);
- skips private (incognito) windows where the browser tells them (Chromium
  browsers do; Safari does not tell them apart);
- keeps the address without its query or fragment, on your Mac, with the
  capture. Settings shows the last address read.

Supported: Safari, Safari Technology Preview, Chrome (and Beta, Canary), Brave,
Edge, Vivaldi, Arc and Crest.
