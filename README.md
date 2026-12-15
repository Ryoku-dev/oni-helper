# Oni Helper

Oni Helper puts a small menu next to selected text on the Ryoku desktop. Explain, translate, summarize or edit a passage, or ask a question in a floating window. Pin the window, resize it, follow up and page through answers. In a supported editor you can apply an edit and undo it.

## Install on Ryoku

Use a Ryoku Wayland session with Quickshell, the Ryoku UI and Lithic QML libraries, Go 1.26 or newer, Python 3, systemd user services and wl-clipboard. Screen capture uses grim. Read aloud needs Piper and a local voice.

```sh
git clone --branch unstable-dev https://github.com/Ryoku-dev/oni-helper.git
cd oni-helper
./install.sh --shortcuts
```

On Niri, `--shortcuts` adds two bindings to your user override after validating the configuration. Existing conflicting shortcuts stop the install. Omit the flag to install only the service. Other compositors can bind the same commands with their shortcut editor.

| Gesture | Command | Effect |
|---|---|---|
| Tap **Right Alt** three times, at most 300 ms apart | `oni-helper tap` once per press | Open the question box with the current selection |
| **Super + Shift + O** | `oni-helper open` | Show selection actions, or the question box if there is no selection |
| **Esc** | `oni-helper dismiss` | Close the current surface |

`oni-helper summon` opens the question box directly. `oni-helper status` shows the state without printing the selected text. `oni-helper disable` and `oni-helper enable` turn the helper off and on.

## Connect the browser

For an existing Ryoku 1.1.0 Chromium extension, run the following command and reload the extension in `chrome://extensions` if Chromium is already running.

```sh
./browser/register.py install "$HOME/.local/bin/oni-helper"
```

The extension reports selections from supported pages so the menu can open automatically. The desktop owns the keyboard shortcuts. The [browser guide](browser/README.md) covers unpacked builds, other browsers, the native messaging host and site exclusions.

## Answers and privacy

Choose a model using the [model and speech guide](docs/engine.md). The service starts without a model. To enable answers, set `ONI_HELPER_MODEL` in `~/.config/oni-helper/model.env` and restart `oni-helper.service`. The default API address is `http://127.0.0.1:11434/v1`. A remote endpoint requires explicit opt-in.

Selecting text does not send it to a model. Running an action or submitting a question sends the relevant text and any context you added to the configured model. Conversations stay in memory. Saved actions and kept excerpts are local. Review sensitive text before sending or saving it.

## Update or remove

Run the installer again after updating the checkout. It checks the previous installation before replacing managed files. Remove the browser registration first to restore the earlier native host.

```sh
./browser/register.py remove
./uninstall.sh
```

Uninstall removes the managed bindings, service, binary and UI. It leaves settings, saved actions, excerpts and the browser extension in place.

## Tests

```sh
go test -race ./...
go vet ./...
(cd browser/crx3 && go test ./...)
node --test ui/helper/*.test.cjs browser/test/*.mjs
python3 browser/test/register_test.py
python3 tests/test_install.py
ui/tests/smoke.sh
tests/shortcut-smoke.sh
```

The two smoke tests use isolated homes and nested Niri sessions. They need the Ryoku QML libraries, Xvfb, xauth, xdotool, wtype, dbus-run-session and systemd-analyze. The shortcut test builds the service, presses Right Alt three times, submits a question to a local test server and checks that uninstall restores the original configuration.

## Source history

Recovered from [Ryoku revision 23362e315](https://github.com/Ryoku-dev/ryoku/tree/23362e315eef503cbd27d8b5525990f66fa80a44) before the desktop split. The `recovered` tag preserves the original extracted files, including the settings page and integration code that depended on the old desktop. That tag is a source snapshot. Use `unstable-dev` for the standalone application.

The standalone app uses its own service, settings and model connection. The former Ryoni settings page, tool approvals, chat handoff, voice dictation and region picker depend on retired components and are outside the standalone build. The [license](LICENSE) is GPLv3. The inherited [NOTICE](NOTICE) records attribution for the original desktop, including components outside this extraction.
