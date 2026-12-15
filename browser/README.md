# Ryoku browser extension

The extension sends web selections to the standalone Oni Helper, which draws
the floating controls. It can also replace selected text on request, highlight
a passage and apply the Ryoku palette. It works with the existing Ryoku 1.1.0
extension ID.

## Connect a browser

The desktop installer includes both unpacked builds. In **Ryoku Hub →
Apps → Oni Helper**, turn on the helper and browser selections, then choose
the browser. **Copy path** copies the Chromium directory or the Firefox
manifest without changing the browser. The same controls are available
from the installed command.

```sh
oni-helper browser list
oni-helper browser install chromium
oni-helper browser open chromium
oni-helper browser status
oni-helper browser remove chromium
```

Replace `chromium` with `google-chrome`, `brave`, `vivaldi`,
`microsoft-edge`, `firefox`, `zen` or `librewolf`. Use `oni-helper browser
enable` or `oni-helper browser disable` to control selection actions.

- **Chromium** can request installation from the desktop's verified
  helper-enabled CRX through the user's External Extensions directory.
  It also recognizes the signed 1.2.0 build at
  `~/.local/share/oni-helper/browser/ryoku-1.2.0.crx` when its digest matches.
  Restart Chromium and approve the extension. Existing records stay intact.
  If the signed build is missing, use the unpacked extension.
- **Chromium-based browsers** can load the extension from
  `~/.local/share/oni-helper/browser/dist/chromium`. In the extension manager,
  enable Developer mode, then choose **Load unpacked**.
- **Firefox, Zen and LibreWolf** share a native messaging host. In each
  browser, visit `about:debugging#/runtime/this-firefox`, choose **Load
  Temporary Add-on** and select
  `~/.local/share/oni-helper/browser/dist/firefox/manifest.json`. Repeat
  after each restart. The installer leaves signature enforcement in place.

The list reports native host registration, extension files and pending
approval separately. An unpacked extension can be active without an entry
in the browser's extension directory. Check `browser status` for a live
connection. The theme-only build shares the same ID, so only the helper
handshake counts. Reload the extension after changing hosts.

For source development, `./build.sh` creates local `dist` directories.
`./register.py install "$(command -v oni-helper)" --browser brave` registers
just the native host. An existing `ryoku_theme.json` is backed up to
`.ryoku_theme.before-oni-helper`. Use `./register.py remove --browser brave`
to restore it. If the registration changed independently, inspect it first.

## Palette

The `ryoku_theme` native host sends the current Ryoku palette on connection
and when it changes. Firefox applies the palette to browser controls via
`browser.theme.update`. The content script exposes palette roles as CSS
variables and can recolor pages when enabled in the popup.

## Oni Helper

The native host runs `oni-helper browser-host`. It subscribes to the
standalone daemon over a local socket and relays the helper switch and
excluded sites to the extension. If the connection drops, the host disables
selection forwarding until it reconnects. The palette remains available.

When the helper is enabled, the background script registers
`src/helper-core.js` and `src/helper.js` for supported pages outside
the exclusion list. It ignores selections in private windows. Turning
the helper off unregisters these scripts and detaches them from open tabs.

With extension 1.2.0 or newer, right-click an image on a web page and
choose **Ask Oni about this image**. Oni opens the image in the desktop
helper. You can ask a question or translate the text in the image. Reload
an unpacked extension after updating it to enable the new context menu.

Only choosing the menu item requests the image. Private windows and
excluded pages are ignored. The extension redraws just the chosen image
as a PNG, at most 1600 pixels on its longest edge and 2 MiB. If the page
cannot read a cross-origin image, the extension tries the image address
once without cookies or a referrer and refuses redirects. For a protected
image, select a region on the desktop instead.

The native protocol uses a four-byte native-endian length followed by UTF-8
JSON. The background script validates each page message against the sender,
tab, frame and site. It rate-limits selections before forwarding them.

| type | fields |
|---|---|
| `selection` | `tab, frame, text, rect{x,y,w,h}, point{x,y}\|null, dpr, zoom, mode: read\|write, editable, url, title` |
| `image` | `tab, frame, url, title, data` (base64 PNG, empty if unreadable) |
| `clear` | `tab` |
| `page` | `tab, req, text, title, url, lang, truncated` (reply to `collect`) |
| `done` | `tab, req, op, ok, reason` (`changed`, `nofield`, `secret`) |
| `site` | `origin, off` (popup's "turn off on this site") |
| `hello` | `ext, features` |

`rect` and `point` are CSS px in the top viewport (same-origin frames are
summed; for a cross-origin frame both stay in that frame, which the desktop's
pointer calibration absorbs). `point` is the pointer-up spot of a mouse
selection, null for a keyboard one. `url` is origin and path: queries and
fragments never leave the browser.

Desktop to content script: `insert{text}`, `replace{text, expect}`,
`undo{text, expect}`, `highlight{}` / `highlight{clear:true}`,
`collect{what:"page"}`, `dismiss{}`, each with `req` and `tab`.

Never touched: password, one-time-code and card fields (by type,
`autocomplete` token, `-webkit-text-security`, or a password form marked
`autocomplete=off`). Readable page text skips every form control and never
contains an input value. Highlights use the CSS Custom Highlight API (no page
DOM change) where the browser has it, and are kept per page in
`storage.local` as text-quote anchors.

## Tests

```sh
node --test test/*.mjs
python3 test/register_test.py
(cd crx3 && go test ./...)
(cd .. && go test ./cmd/oni-helper -run TestBrowser)
```

## Signing

Run `./sign.sh` with `RYOKU_CRX_KEY` set to the path of the Chromium signing
key to produce `ryoku-theme.crx`. Firefox release builds require an AMO-signed
add-on. Set `WEB_EXT_API_KEY` and `WEB_EXT_API_SECRET` in your signing
environment for `ryoku-theme.xpi`. Keep signing credentials outside the
repository. Unpacked development builds need no signing credentials.

The public key in `manifest.chromium.json` pins the Chromium extension ID to
`anelliohcjmclnbdmacmnnbjoogpifaa`. The signing script checks that the
supplied key matches this ID before packaging.
