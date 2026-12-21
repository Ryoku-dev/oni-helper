# Ryoku browser extension

One Ryoku toolbar menu controls the live desktop palette and Oni Helper. You can recolor web pages, follow the browser theme in Firefox and Zen, ask about selected text or images, exclude a site, and open a blank composer. New colors appear without reloading an open tab.

## Connect a browser

The installer ships signed Chromium and Firefox builds. Enabling Oni Helper with browser selections on sets up the default supported browser. It also updates previously connected Chromium installations. It never starts a browser during automatic setup. Disconnecting prevents automatic reconnection.

```sh
oni-helper browser list
oni-helper browser setup
oni-helper browser install zen
oni-helper browser open zen
oni-helper browser status
oni-helper browser remove zen
```

- **Chromium** reads the verified CRX from the user’s External Extensions directory. Restart Chromium and approve Ryoku if prompted.
- **Zen, Firefox and LibreWolf** share a native messaging host. User-owned browser installations can load the verified XPI after a restart through a removable `normal_installed` policy. On system installations, use **Open** to approve the signed extension. Select **Help with selections** in the toolbar menu to grant the optional permission for page content and addresses. The theme works without this permission.
- **Brave, Google Chrome, Microsoft Edge and Vivaldi** can connect an existing installation. Where per-user automatic installation is unavailable, open the extension manager, turn on developer mode and load the unpacked Chromium directory shown in Ryoni.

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
`browser.theme.update`. Pages get no styles while **Recolor web pages** is
off. Turning it on applies just the page background, text and link colors;
the extension does not expose palette variables to pages.

## Oni Helper

The native host runs `oni-helper browser-host`. It subscribes to the
standalone daemon over a local socket and relays the helper switch and
excluded sites to the extension. If the connection drops, the host disables
selection forwarding until it reconnects. The palette remains available.

When the helper is enabled, the background script registers
`src/helper-core.js` and `src/helper.js` for supported pages outside
the exclusion list. It ignores selections in private windows. Turning
the helper off unregisters these scripts and detaches them from open tabs.
In a connected browser, the shortcut uses only the extension's active selection;
it does not read text from accessibility or the last system selection.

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
environment for `ryoku-theme.xpi` and install `web-ext` before signing. Keep signing credentials outside the
repository. Unpacked development builds need no signing credentials.

The public key in `manifest.chromium.json` pins the Chromium extension ID to
`anelliohcjmclnbdmacmnnbjoogpifaa`. The signing script checks that the
supplied key matches this ID before packaging. Copy both signed builds into `packages/` with the manifest version in the filename, pin their SHA-256 digests in `register.py`, and run `python3 test/register_test.py` to verify the source contents.
