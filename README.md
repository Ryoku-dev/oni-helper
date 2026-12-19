# Oni Helper

Oni Helper puts a small menu next to selected text on the Ryoku desktop. Explain, translate, summarize or edit a passage, or ask a question in a floating window. Pin the window, resize it, follow up and page through answers. In a supported editor you can apply an edit and undo it.

## Install on Ryoku

Use a Ryoku Wayland session with Quickshell, the Ryoku UI and Lithic QML libraries, Go 1.26 or newer, Python 3, systemd user services and wl-clipboard. Screen capture uses grim. Read aloud needs Piper and a local voice.

```sh
git clone --branch unstable-dev https://github.com/Ryoku-dev/oni-helper.git
cd oni-helper
./install.sh --shortcuts
```

Open **Ryoni → Settings → Oni Helper**. Turn on the system helper. Oni uses Ryoku Ember by default: with a Ryoku Ember plan and a signed-in Ryoku Account there is nothing to set up. To use something else, select **Choose model** next to **Ryoni**, **Pi** or **OMP**. The model you choose applies only to Oni. Use **Show on browser selections** to control the automatic menu separately. If a harness is unavailable, the page links to the corresponding account or harness settings.

`--shortcuts` adds the two bindings to your custom shortcuts in Ryoku Settings, so they work on Umbriel, niri and Hyprland. A key combination already in use is reported and left out; the install still finishes. Omit the flag on a fresh install to use just the launcher and service. Upgrades move the bindings an older installer wrote into niri's `user.kdl`, including the old Right Alt one.

| Gesture | Command | Effect |
|---|---|---|
| **Super + /** | `oni-helper toggle` | Ask about a selection or start a question. Press again to close |
| **Super + Shift + O** | `oni-helper open` | Show selection actions, or the question box if there is no selection |
| **Esc** | `oni-helper dismiss` | Stop a reply in progress or close the current surface |

Find **Oni Helper** in the app launcher or run `oni-helper summon`. Use `oni-helper settings` to open its page in Ryoni. Type a follow-up directly in an answer. Click outside once to close an unpinned bubble and stop its reply. Pin the answer to keep it open while you work elsewhere. **Shift + Enter** starts a new line in the prompt.

`oni-helper status` shows the state without printing the selected text. `oni-helper disable` and `oni-helper enable` turn the helper off and on.

The selection bar shows up to eight pinned actions as icons. Hover an icon for its name or use keys **1–8**. The arrow beside Translate opens a searchable language list. Answers scroll in place and remember a size you set by dragging the corner.

On a web page with extension 1.2.0 or later, right-click an image and choose **Ask Oni about this image**. Type your question and press Enter. The **Image** chip controls whether Oni sends the image to your chosen model.

## Connect the browser

Open **Ryoku Hub → Apps → Oni Helper**. Turn on **Enable Oni Helper** and **Show on browser selections**. **Open Ryoni** takes you to the same model settings as the app. Choose your browser before installing. Choosing a browser or using **Copy path** leaves the browser unchanged.

- **Install** requests the verified, signed Ryoku extension in Chromium when the desktop provides it. Restart Chromium and approve the extension.
- **Connect** links an existing compatible installation. Reload the extension or restart the browser.
- **Set up** connects the browser, copies the path after confirmation and opens the extension manager. In a Chromium browser, enable Developer mode and choose **Load unpacked**. In Firefox, Zen or LibreWolf, choose **Load Temporary Add-on** and select the copied manifest. Temporary add-ons last until restart.

Use **Copy path** to repeat the manual step. If your browser does not open the manager, enter the address shown beside **Open**. Return to Hub to check for **Connected**. The palette-only extension has the same ID and cannot supply selection actions on its own.

The extension reports selections from supported pages so the menu can open automatically. The desktop owns the keyboard shortcuts. The [browser guide](browser/README.md) covers unpacked builds, other browsers, the native messaging host and site exclusions.

## Answers and privacy

Ryoni uses the account for your selected harness and provider. Opening the helper does not ask a model anything. If you prefer a standalone OpenAI-compatible endpoint, the [model and speech guide](docs/engine.md) covers that setup; setting `ONI_HELPER_MODEL` replaces the Ember default. An explicit choice in Ryoni takes precedence over both.

Selecting text does not send it to a model. Running an action or submitting a question sends the relevant text and any context you added to the configured model. Conversations stay in memory. Saved actions and kept excerpts are local. Review sensitive text before sending or saving it.

## Update or remove

Run the installer again after updating the checkout. It checks the previous installation before replacing managed files. Use **Disconnect** in Hub to restore a browser's previous registration, then restart the browser. To uninstall the helper, run `./uninstall.sh`. It restores managed browser registrations and removes the service, launcher, the shortcuts it added, UI and bundled extension files. Settings, saved actions and excerpts stay on disk. Remove any remaining extension entry in the browser.

## Tests

```sh
go test -race ./...
go vet ./...
(cd browser/crx3 && go test ./...)
node --test ui/helper/*.test.cjs browser/test/*.mjs
python3 browser/test/register_test.py
python3 tests/test_install.py
ui/tests/smoke.sh [niri|umbriel]
RYOKU_DESKTOP=<desktop checkout> tests/shortcut-smoke.sh [niri|umbriel]
```

The two smoke tests use isolated homes and a private niri on Xvfb; with `umbriel` they run inside an Umbriel nested in it. They need the Ryoku QML libraries, Xvfb, xauth, xdotool, wtype, dbus-run-session and systemd-analyze, plus Umbriel for its runs. The shortcut test builds `ryoku-hub` and the window-manager provider from the desktop checkout, renders its shipped config, installs with `--shortcuts`, checks that Right Alt stays free, opens Oni with the shortcut, submits a question to a local test server and checks that uninstall removes the shortcuts.

## Source history

Recovered from [Ryoku revision 23362e315](https://github.com/Ryoku-dev/ryoku/tree/23362e315eef503cbd27d8b5525990f66fa80a44) before the desktop split. The `recovered` tag preserves the original extracted files, including the settings page and integration code that depended on the old desktop. That tag is a source snapshot. Use `unstable-dev` for the standalone application.

The standalone app uses its own service, settings and model connection. The current Ryoni integration supports settings and replies without agent tools, conversation handoff or voice dictation. The [license](LICENSE) is GPLv3. The inherited [NOTICE](NOTICE) records attribution for the original desktop, including components outside this extraction.
