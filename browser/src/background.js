// Ryoku background: bridges the desktop palette into the browser, and relays
// Oni Helper between the page scripts and the desktop.
// MV3 service worker (Chromium) and MV2 background script (Firefox) both run this.
const api = globalThis.browser || globalThis.chrome;
const HOST = "ryoku_theme";
// Firefox lists helper-core.js beside this script; the Chromium worker loads it.
if (typeof RyokuHelperCore === "undefined" && typeof importScripts === "function") importScripts("helper-core.js");
const core = globalThis.RyokuHelperCore;
const call = (obj, name, ...args) => core.call(api, obj, name, ...args);

// M3 role -> Firefox theme.colors mapping (ported from caelestia-firefox).
function themeColors(c) {
  return {
    frame: c.surface_dim || c.surface,
    frame_inactive: c.surface_dim || c.surface,
    toolbar: c.surface_container,
    toolbar_text: c.on_surface,
    toolbar_field: c.surface_bright,
    toolbar_field_text: c.on_surface_variant,
    toolbar_field_focus: c.surface_bright,
    toolbar_field_text_focus: c.on_surface,
    toolbar_field_border: c.surface_bright,
    toolbar_field_border_focus: c.primary,
    toolbar_field_highlight: c.primary,
    toolbar_field_highlight_text: c.on_primary,
    toolbar_top_separator: c.surface_container,
    toolbar_bottom_separator: c.surface,
    tab_selected: c.surface_container,
    tab_line: c.primary,
    tab_text: c.on_surface,
    tab_background_text: c.on_surface_variant,
    tab_loading: c.primary,
    icons: c.secondary,
    icons_attention: c.primary,
    popup: c.surface_container,
    popup_text: c.on_surface,
    popup_border: c.outline_variant,
    popup_highlight: c.primary,
    popup_highlight_text: c.on_primary,
    ntp_background: c.surface,
    ntp_text: c.on_surface,
    ntp_card_background: c.surface_container,
    bookmark_text: c.on_surface,
    button_background_hover: c.surface_container_high,
    button_background_active: c.surface_container_highest,
    sidebar: c.surface_container_high,
    sidebar_text: c.on_surface,
    sidebar_highlight: c.secondary_container,
    sidebar_highlight_text: c.on_secondary_container,
  };
}

// Firefox only: live chrome recolor. Chromium has no theme.update at runtime.
let palette;
let followTheme = true;
let themeQueue = Promise.resolve();

// Both the native host and the optional Zen palette stream feed this path.
// Never interpolate a value from a local process into CSS without validation.
function receivePalette(msg) {
  const colors = {};
  for (const [role, value] of Object.entries(msg.colors || {})) {
    if (/^[a-z][a-zA-Z0-9_]{0,63}$/.test(role) && typeof value === "string" && /^#[0-9a-f]{6}$/i.test(value)) {
      colors[role.replace(/[A-Z]/g, c => "_" + c.toLowerCase())] = value;
    }
  }
  if (!colors.surface || !colors.on_surface || !colors.primary) return;
  const [r, g, b] = colors.surface.slice(1).match(/../g).map(v => parseInt(v, 16));
  const mode = 299 * r + 587 * g + 114 * b >= 127500 ? "light" : "dark";
  palette = { colors, mode };
  // storage.onChanged updates open tabs, including those loaded before us.
  api.storage.local.set({ ryokuPalette: palette });
  if (followTheme) applyBrowserTheme();
}

function applyBrowserTheme() {
  if (!api.theme?.update) return;
  themeQueue = themeQueue.then(() => {
    if (!followTheme) return api.theme.reset();
    if (!palette) return;
    const colors = Object.fromEntries(Object.entries(themeColors(palette.colors)).filter(([, value]) => value));
    return api.theme.update({
      colors,
      properties: { color_scheme: palette.mode, content_color_scheme: palette.mode },
    });
  }).catch(() => {});
}

// Palette-only installations can still follow the desktop without a helper.
// Never send page or selection data to this loopback service.
let events;
function paletteFallback() {
  if (events || !api.theme || typeof EventSource === "undefined") return;
  events = new EventSource("http://127.0.0.1:47616/v1/events");
  events.onmessage = event => {
    try { receivePalette({ colors: JSON.parse(event.data) }); }
    catch { /* Ignore an incomplete update. */ }
  };
}

// --- Oni Helper ------------------------------------------------------------
//
// The desktop sends {type:"settings", enabled, disabledSites}. While enabled,
// the helper script is registered for every page except the off sites and
// injected into the tabs already open; while off, nothing is registered and
// the scripts already in pages detach. Content messages are untrusted: each is
// rebuilt by core.fromContent, bound to the sender's tab and frame, checked
// against the off list and rate-limited before it reaches the desktop.

const HELPER_FILES = ["src/helper-core.js", "src/helper.js"];
const HELPER_SCRIPT_ID = "ryoku-helper";
let helper = { enabled: false, disabledSites: [] };
let desktop = helper;
// Some Firefox builds omit browser_specific_settings at runtime.
const dataTypes = api.runtime.getManifest().manifest_version === 2 ? ["browsingActivity", "websiteContent"] : null;
let consent = !dataTypes;
let paused = false;
let initialized = false;
function syncHelper() {
  const action = api.action || api.browserAction;
  const needsConsent = desktop.enabled && !consent;
  if (action?.setBadgeText) call(action, "setBadgeText", { text: needsConsent ? "•" : "" }).catch(() => {});
  if (action?.setTitle) call(action, "setTitle", { title: needsConsent ? "Allow Oni to read selections" : "Ryoku" }).catch(() => {});
  applyHelperSettings({
    enabled: initialized && desktop.enabled && consent && !paused,
    disabledSites: desktop.disabledSites,
  });
}
let registered = null; // Firefox contentScripts handle, or true on Chromium
let registering = Promise.resolve();
let pendingSelection;
let selected;
const allow = core.limiter(20, 1000);

function postHost(msg) {
  if (!port) return;
  try {
    port.postMessage(msg);
  } catch (e) {
    // port closed under us; onDisconnect reconnects
  }
}

function sendTab(tab, message, frame) {
  const args = typeof frame === "number" ? [tab, message, { frameId: frame }] : [tab, message];
  call(api.tabs, "sendMessage", ...args).catch(() => {}); // no receiver: script not in that tab
}

function eachTab(fn) {
  call(api.tabs, "query", {}).then(
    (tabs) => {
      for (const t of tabs || []) if (t.id != null && core.pageAllowed(t.url || "")) fn(t);
    },
    () => {}
  );
}

async function unregisterHelper() {
  const handle = registered;
  registered = null;
  try {
    if (handle && handle !== true) await handle.unregister();
    // Chromium keeps registrations across worker restarts: drop ours by id
    // whatever this worker remembers.
    else if (api.scripting && api.scripting.unregisterContentScripts) {
      await call(api.scripting, "unregisterContentScripts", { ids: [HELPER_SCRIPT_ID] });
    }
  } catch (e) {
    // already gone
  }
}

async function registerHelper() {
  await unregisterHelper();
  const spec = {
    matches: ["<all_urls>"],
    excludeMatches: core.excludeMatches(helper.disabledSites),
    allFrames: true,
    runAt: "document_idle",
  };
  try {
    if (api.contentScripts && api.contentScripts.register) {
      registered = await api.contentScripts.register(Object.assign({ js: HELPER_FILES.map((file) => ({ file })) }, spec));
    } else if (api.scripting && api.scripting.registerContentScripts) {
      await call(api.scripting, "registerContentScripts", [Object.assign({ id: HELPER_SCRIPT_ID, js: HELPER_FILES, persistAcrossSessions: false }, spec)]);
      registered = true;
    }
  } catch (e) {
    registered = null;
  }
}

function injectOpenTabs(previousSites) {
  eachTab((t) => {
    const host = core.hostOf(t.url);
    if (t.incognito || !helper.enabled || core.siteOff(host, helper.disabledSites)) return;
    if (previousSites && !core.siteOff(host, previousSites)) return;
    if (api.scripting && api.scripting.executeScript) {
      call(api.scripting, "executeScript", { target: { tabId: t.id, allFrames: true }, files: HELPER_FILES }).catch(() => {});
    } else if (api.tabs.executeScript) {
      // Firefox MV2: one file per call, in order.
      HELPER_FILES.reduce(
        (prev, file) => prev.then(() => call(api.tabs, "executeScript", t.id, { file: "/" + file, allFrames: true, runAt: "document_idle" })),
        Promise.resolve()
      ).catch(() => {});
    }
  });
}

const IMAGE_MENU = "oni-image";
async function syncImageMenu() {
  if (!api.contextMenus) return;
  // Chromium persists items across service worker restarts.
  await call(api.contextMenus, "removeAll");
  if (helper.enabled) api.contextMenus.create({
    id: IMAGE_MENU, title: "Ask Oni about this image", contexts: ["image"],
    documentUrlPatterns: ["http://*/*", "https://*/*"],
  });
}

// Cross-origin pixels taint the page canvas. Only fetch the URL supplied by
// the browser's menu, without cookies, redirects, or a referring page.
async function publicImage(src) {
  if (!core.pageAllowed(src)) return "";
  const response = await fetch(src, {
    credentials: "omit", referrerPolicy: "no-referrer", redirect: "error",
    cache: "force-cache", signal: AbortSignal.timeout(10000),
  });
  const type = response.headers.get("content-type") || "";
  const limit = 16 * 1024 * 1024;
  if (!response.ok || !type.startsWith("image/") || Number(response.headers.get("content-length")) > limit) {
    await response.body?.cancel();
    return "";
  }
  const reader = response.body.getReader();
  const chunks = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.length;
    if (size > limit) { await reader.cancel(); return ""; }
    chunks.push(value);
  }
  const bitmap = await createImageBitmap(new Blob(chunks, { type }));
  try { return await core.imagePNG(bitmap); }
  finally { bitmap.close(); }
}

async function askImage(info, tab) {
  if (info.menuItemId !== IMAGE_MENU || !helper.enabled || !tab?.active || tab.incognito || !info.srcUrl) return;
  const frame = info.frameId ?? 0;
  const page = frame ? info.frameUrl : info.pageUrl;
  const allowed = url => core.pageAllowed(url) && !core.siteOff(core.hostOf(url), helper.disabledSites);
  if (!allowed(page) || !allowed(tab.url)) return;
  const original = helper;
  let data = "";
  try {
    const reply = await call(api.tabs, "sendMessage", tab.id, {
      type: "ryoku-image", src: info.srcUrl, page,
    }, { frameId: frame });
    if (reply === "cross-origin") data = await publicImage(info.srcUrl);
    else if (typeof reply === "string" && reply.startsWith("iVBORw0KGgo") && reply.length <= Math.ceil(core.MAX_IMAGE / 3) * 4) data = reply;
  } catch (e) {
    // An empty attachment lets Oni explain how to select a region instead.
  }
  const current = await call(api.tabs, "get", tab.id).catch(() => null);
  if (helper !== original || !current?.active || current.incognito || current.url !== tab.url) return;
  postHost({ type: "image", tab: tab.id, frame, url: core.scrubURL(page), title: core.clampText(tab.title, 512), data });
}

if (api.contextMenus) api.contextMenus.onClicked.addListener(askImage);

function applyHelperSettings(next) {
  const was = helper;
  helper = next;
  api.storage.local.set({ ryokuHelper: helper });
  const changed = was.enabled !== helper.enabled || was.disabledSites.join(",") !== helper.disabledSites.join(",");
  if (!changed) return;
  clearSelections(() => true);
  registering = registering.then(async () => {
    if (was.enabled !== helper.enabled) await syncImageMenu().catch(() => {});
    if (helper.enabled) {
      await registerHelper();
      injectOpenTabs(was.enabled ? was.disabledSites : null);
    } else {
      await unregisterHelper();
    }
  });
  // Scripts already in pages follow the new settings at once.
  eachTab((t) => sendTab(t.id, Object.assign({ type: "ryoku-helper-settings" }, helper)));
}

// fromHostHelper forwards a desktop message to the tab (and frame) it names.
function fromHostHelper(m) {
  if (!helper.enabled || typeof m.tab !== "number") return;
  const msg = core.fromHost(m);
  if (!msg) return;
  const frame = msg.type === "dismiss" ? undefined : (msg.frame ?? (selected?.tab === m.tab ? selected.frame : undefined));
  if (msg.type === "collect") sendTab(m.tab, { type: "ryoku-helper", msg }, 0);
  else sendTab(m.tab, { type: "ryoku-helper", msg }, frame);
  if (msg.type === "dismiss") clearSelections(s => s.tab === m.tab);
}

function clearSelections(matches, focus = false) {
  if (pendingSelection && matches(pendingSelection)) pendingSelection = null;
  if (!selected || !matches(selected)) return;
  postHost({ type: "clear", tab: selected.tab, frame: selected.frame, ...(focus && { reason: "focus" }) });
  // A tab change or navigation still needs to reach a pill that took focus.
  if (!focus) selected = null;
}

async function forwardSelection(msg, senderTab) {
  const pending = { tab: msg.tab, frame: msg.frame, windowId: senderTab.windowId };
  pendingSelection = pending;
  try {
    const tab = await call(api.tabs, "get", pending.tab);
    if (!tab.active || tab.incognito || tab.windowId !== pending.windowId || tab.url !== senderTab.url) return;
    const zoom = await call(api.tabs, "getZoom", pending.tab).catch(() => 1);
    const win = await call(api.windows, "get", pending.windowId);
    if (pendingSelection !== pending || !helper.enabled || !win.focused) return;
    selected = pending;
    msg.zoom = typeof zoom === "number" && isFinite(zoom) && zoom > 0 ? zoom : 1;
    postHost(msg);
  } catch {
    // The tab or window can disappear between the event and the live lookup.
  } finally {
    if (pendingSelection === pending) pendingSelection = null;
  }
}

function fromContentHelper(m, sender) {
  if (!helper.enabled || !sender || sender.id !== api.runtime.id || !sender.tab || sender.tab.id == null) return;
  if (sender.tab.incognito) return;
  const url = sender.url || sender.tab.url || "";
  if (![url, sender.tab.url].every(page => core.pageAllowed(page) && !core.siteOff(core.hostOf(page), helper.disabledSites))) return;
  const msg = core.fromContent(m);
  if (!msg) return;
  const tab = sender.tab.id;
  const frame = typeof sender.frameId === "number" ? sender.frameId : 0;
  msg.tab = tab;
  msg.frame = frame;
  if (msg.type === "clear") clearSelections(s => s.tab === tab && s.frame === frame, msg.reason === "focus");
  else if (msg.type === "selection") {
    if (sender.tab.active && allow(tab)) forwardSelection(msg, sender.tab);
  } else {
    if (msg.type === "done") msg.background = sender.tab.active === false;
    postHost(msg);
  }
}

// The popup's "off on this site" goes to the desktop, which owns the list, so
// every browser agrees; the new list comes back as settings.
function siteOffFromPopup(m) {
  const host = core.normHost(m.host);
  if (host) postHost({ type: "site", origin: host, off: m.off !== false });
}

api.tabs.onRemoved?.addListener(tab => clearSelections(s => s.tab === tab));
api.tabs.onUpdated?.addListener((tab, change) => {
  if (change.url || change.status === "loading") clearSelections(s => s.tab === tab);
});
api.tabs.onActivated?.addListener(({ tabId, windowId }) => clearSelections(s => s.windowId === windowId && s.tab !== tabId));
api.windows.onFocusChanged?.addListener(windowId => clearSelections(s => s.windowId !== windowId, windowId === -1));

// --- Native host ------------------------------------------------------------

let port = null;
let connected = false;
let retry = 0;
let retryTimer;
function handleMessage(msg) {
  if (!msg || typeof msg !== "object") return;
  if (msg.colors) {
    events?.close();
    events = null;
    receivePalette(msg);
    return;
  }
  if (msg.type === "settings") {
    if (!palette) paletteFallback();
    desktop = core.settings(msg);
    syncHelper();
    return;
  }
  fromHostHelper(msg);
}

function disconnected() {
  port = null;
  connected = false;
  desktop = { enabled: false, disabledSites: desktop.disabledSites };
  syncHelper();
  paletteFallback();
  retry = Math.min(retry + 1, 7);
  retryTimer = setTimeout(connect, Math.min(5000 * 2 ** (retry - 1), 300000));
}

function hello() {
  const features = consent && !paused ? ["palette", "helper", "field-id"] : ["palette"];
  postHost({ type: "hello", ext: api.runtime.getManifest().version, features });
}

function connect() {
  if (port) return;
  clearTimeout(retryTimer);
  try {
    port = api.runtime.connectNative(HOST);
  } catch {
    disconnected();
    return;
  }
  port.onMessage.addListener(m => {
    retry = 0;
    connected = true;
    handleMessage(m);
  });
  port.onDisconnect.addListener(() => {
    void api.runtime.lastError;
    disconnected();
  });
  hello();
}

async function readConsent() {
  if (!dataTypes) return true;
  try {
    const granted = (await api.permissions.getAll()).data_collection;
    return dataTypes.every(type => granted.includes(type));
  } catch {
    return false;
  }
}

async function refreshConsent() {
  consent = await readConsent();
  syncHelper();
  hello();
}

async function initialize() {
  const [prefs, allowed] = await Promise.all([
    call(api.storage.local, "get", ["pauseOni", "followTheme", "ryokuPalette"]).catch(() => ({})),
    readConsent(),
  ]);
  paused = !!prefs.pauseOni;
  followTheme = prefs.followTheme !== false;
  if (!palette) palette = prefs.ryokuPalette;
  consent = allowed;
  initialized = true;
  syncHelper();
  connect();
}

// Only the packaged toolbar popup may change the desktop exclusions or open
// a composer. Content scripts always have a tab and go through fromContent.
api.runtime.onMessage.addListener((m, sender, reply) => {
  if (!m || typeof m !== "object") return;
  if (m.type === "ryoku-helper") {
    fromContentHelper(m.msg, sender);
    return;
  }
  if (!sender || sender.id !== api.runtime.id || sender.tab || sender.url !== api.runtime.getURL("src/popup.html")) return;
  if (m.type === "ryoku-reconnect") connect();
  if (m.type === "ryoku-helper-site-off" && helper.enabled) siteOffFromPopup(m);
  if (m.type === "ryoku-compose" && helper.enabled) postHost({ type: "compose" });
  reply({ enabled: helper.enabled, connected, desktop: desktop.enabled, consent, paused,
    disabledSites: helper.disabledSites, streaming: events?.readyState === 1 });
});

api.storage.onChanged?.addListener((changes, area) => {
  if (area !== "local") return;
  if (changes.followTheme) {
    followTheme = changes.followTheme.newValue !== false;
    applyBrowserTheme();
  }
  if (changes.pauseOni) {
    paused = !!changes.pauseOni.newValue;
    syncHelper();
    hello();
  }
});
if (dataTypes) {
  api.permissions.onAdded.addListener(refreshConsent);
  api.permissions.onRemoved.addListener(refreshConsent);
}
if (api.runtime.onStartup) api.runtime.onStartup.addListener(() => { if (initialized) connect(); });
if (api.runtime.onInstalled) api.runtime.onInstalled.addListener(() => { if (initialized) connect(); });
registering = registering.then(unregisterHelper).then(syncImageMenu).catch(() => {});
initialize();
