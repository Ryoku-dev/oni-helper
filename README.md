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

`--shortcuts` registers both actions in Ryoku Settings on Umbriel, niri and Hyprland. Existing custom shortcuts stay yours. Upgrades migrate earlier installer bindings, including Super + / and the old Right Alt shortcut. If another action already uses the new keys, clear the conflict in Ryoku Settings and run `oni-helper shortcuts repair`. You can inspect the actual shortcut with `oni-helper shortcuts status`.

| Gesture | Command | Effect |
|---|---|---|
| **Super + Alt + Space** | `oni-helper toggle` | Ask about a selection or start a question. Press again to close |
| **Super + Shift + O** | `oni-helper open` | Show selection actions, or the question box if there is no selection |
| **Esc** | `oni-helper dismiss` | Stop a reply in progress or close the current surface |

Find **Oni Helper** in the app launcher or run `oni-helper summon`. Use `oni-helper settings` to open its page in Ryoni. Type a follow-up directly in an answer. Click outside once to close an unpinned bubble and stop its reply. Pin the answer to keep it open while you work elsewhere. **Shift + Enter** starts a new line in the prompt.

`oni-helper status` shows the state without printing the selected text. `oni-helper disable` and `oni-helper enable` turn the helper off and on.

### Change the model

Select the model chip in the question box, at the foot of **Quick actions**, or the model button in an answer's header, or press **Alt + Down**. The menu lists **Ryoni Auto**, **Ryoni Free** and **Ryoni Paid**, **Ryoku Ember** with its current state, then your Pi and OMP models. Type to search. A model that can't answer now is greyed out with the reason; Ember's row links to your Ryoku Account. Your pick is saved for every surface and in Ryoni's Oni Helper page, and the open answer stays: the next question, follow-ups and **Regenerate** use it. The arrow beside **Regenerate** answers the last question once on another model, as a new page, without changing your choice. Only **Oni Helper settings…** at the bottom of the menu opens Ryoni.

Behind the menu, the helper runs `ryoku-ryoni-engine oni-helper models`, which lists the models without starting Ryoni or sending anything from your selection. If Ryoni isn't installed, the menu shows the current model alone. A pick is saved with the `oni.helper.setTarget` call.

The selection bar shows up to eight pinned actions as icons. Hover an icon for its name or use keys **1–8**. The arrow beside Translate opens a searchable language list. Answers scroll in place and remember a size you set by dragging the corner.

On a web page with extension 1.2.0 or later, right-click an image and choose **Ask Oni about this image**. Type your question and press Enter. The **Image** chip controls whether Oni sends the image to your chosen model.

## Connect the browser

Turn on **Show on browser selections** in Ryoni. The installer connects the default supported browser and keeps an existing Chromium connection up to date. Restart the browser when ready. Confirm the signed **Ryoku** extension if prompted.

Ryoku combines the desktop palette and Oni Helper in one toolbar menu. Use **Recolor web pages** to opt in to changing page colors. In Zen and Firefox, **Help with selections** requests permission to send selected content and page addresses to the desktop helper. The palette works independently.

The extension reports selections from supported pages so the menu can open automatically. The desktop owns the keyboard shortcuts. The [browser guide](browser/README.md) covers unpacked builds, other browsers, the native messaging host and site exclusions.

## Answers and privacy

Ryoni uses the account for your selected harness and provider. Opening the helper does not ask a model anything. If you prefer a standalone OpenAI-compatible endpoint, the [model and speech guide](docs/engine.md) covers that setup; setting `ONI_HELPER_MODEL` replaces the Ember default. An explicit choice in Ryoni takes precedence over both.

Selecting text does not send it to a model. Running an action or submitting a question sends the relevant text, the site host for browser selections, and any context you add. Turn on **Page** in the composer to add the page title and address (without the query or fragment). Oni does not attach desktop window titles. Follow-ups include the previous turns. Answers stay in memory: the newest 32, each until two hours after its last use, dropped the next time you ask, so an answer can wait there until Oni Helper restarts. Text you keep is saved on this computer with its page title and address, the newest 500, until you remove it. Review sensitive text before sending or saving it.

## Update or remove

A copy that came with Ryoni is renewed when Ryoni opens after an update. Copies installed since 26 December 2026 also renew themselves when you log in. An older copy cannot do that, so quit Ryoni once after an update and open it again. A copy you built yourself is left alone at login. Run the installer again after updating the checkout. It checks the previous installation before replacing managed files. Use **Disconnect** in Ryoni or Hub to restore a browser's previous registration, then restart the browser. To uninstall the helper, run `./uninstall.sh`. It restores managed browser registrations and removes the service, launcher, the shortcuts it added, UI and bundled extension files. Settings, saved actions and excerpts stay on disk. Remove any remaining extension entry in the browser.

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

The two smoke tests use isolated homes and a private niri on Xvfb (`ui/tests/smoke.sh` uses a headless Weston where there is no Xvfb, and runs its `surfaces`, `talk` and `ask` parts side by side; name one after the compositor to run it alone); with `umbriel` they run inside an Umbriel nested in it. They need the Ryoku QML libraries, Xvfb, xauth, xdotool, wtype, dbus-run-session and systemd-analyze, plus Umbriel for its runs. The shortcut test builds `ryoku-hub` and the window-manager provider from the desktop checkout, renders its shipped config, installs with `--shortcuts`, checks that Right Alt stays free, opens Oni with the shortcut, submits a question to a local test server and checks that uninstall removes the shortcuts.

## Source history

Recovered from [Ryoku revision 23362e315](https://github.com/Ryoku-dev/ryoku/tree/23362e315eef503cbd27d8b5525990f66fa80a44) before the desktop split. The `recovered` tag preserves the original extracted files, including the settings page and integration code that depended on the old desktop. That tag is a source snapshot. Use `unstable-dev` for the standalone application.

The standalone app uses its own service, settings and model connection. The current Ryoni integration supports settings and replies without agent tools, conversation handoff or voice dictation. The [license](LICENSE) is GPLv3. The inherited [NOTICE](NOTICE) records attribution for the original desktop, including components outside this extraction.
