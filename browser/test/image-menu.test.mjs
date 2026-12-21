import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const source = file => readFileSync(new URL("../" + file, import.meta.url), "utf8");
const settle = () => new Promise(resolve => setImmediate(resolve));
const url = "https://reader.example/article?token=secret#notes";
const image = "https://cdn.example/illustration.png?signature=secret";
const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVQYV2P4DwQACfsD/btbIjQAAAAASUVORK5CYII=";

// Drive the shipped background with Chromium callbacks and Firefox promises.
async function extension(firefox = false, withMenus = true, permissions) {
  const posted = [], menus = [], requests = [], sent = [];
  const tab = { id: 7, windowId: 1, active: true, url, title: "Article" };
  const win = { id: 1, focused: true };
  const event = () => ({ addListener(fn) { this.emit = fn; } });
  const method = fn => firefox ? async (...args) => fn(...args) : (...args) => {
    const cb = args.pop();
    cb(fn(...args));
  };
  const port = { onMessage: event(), onDisconnect: event(), postMessage: m => posted.push(m) };
  const storage = {}, themes = [], badges = [], titles = [];
  const api = {
    runtime: { id: "oni", getManifest: () => permissions ? JSON.parse(source("manifest.firefox.json")) : {},
      getURL: path => "moz-extension://oni/" + path, onMessage: event(), connectNative: () => port },
    permissions: { getAll: async () => ({data_collection: permissions}), onAdded: event(), onRemoved: event() },
    storage: { onChanged: event(), local: { get: method(() => storage), set(data) { Object.assign(storage, data); } } },
    [firefox ? "browserAction" : "action"]: { setBadgeText: method(data => badges.push(data.text)), setTitle: method(data => titles.push(data.title)) },
    theme: firefox ? { update: async data => themes.push(data), reset: async () => themes.push(null) } : undefined,
    contextMenus: { onClicked: event(), removeAll: method(() => menus.splice(0)), create: m => menus.push(m) },
    windows: { get: method(() => win), onFocusChanged: event() },
    tabs: {
      onActivated: event(), onRemoved: event(), onUpdated: event(), getZoom: method(() => 1),
      query: method(() => []), get: method(() => tab),
      sendMessage: method((id, msg, frame) => { sent.push({ id, msg, frame }); return context.pixels; }),
    },
  };
  if (!withMenus) delete api.contextMenus;
  const context = vm.createContext({
    [firefox ? "browser" : "chrome"]: api, URL, clearTimeout, setTimeout, AbortSignal, Blob, btoa,
    FileReader: class {
      async readAsDataURL(blob) {
        const bytes = await Blob.prototype.arrayBuffer.call(blob);
        this.result = "data:" + blob.type + ";base64," + Buffer.from(bytes).toString("base64");
        this.onload();
      }
    },
    fetch: async (url, options) => {
      requests.push({ url, options });
      return new Response(new Blob([Buffer.from(png, "base64")], { type: "image/png" }));
    },
    createImageBitmap: async () => ({ width: 3200, height: 1800, close() {} }),
    OffscreenCanvas: class {
      constructor(width, height) { context.size = [width, height]; }
      getContext() { return { drawImage() {} }; }
      async convertToBlob() {
        const blob = new Blob([Buffer.from(png, "base64")], { type: "image/png" });
        if (firefox) blob.arrayBuffer = () => { throw new Error("Permission denied to access property constructor"); };
        return blob;
      }
    },
  });
  vm.runInContext(source("src/helper-core.js"), context);
  vm.runInContext(source("src/background.js"), context);
  const settings = async (enabled, disabledSites = []) => {
    port.onMessage.emit({ type: "settings", enabled, disabledSites });
    await settle();
  };
  const click = async (info = {}, override = {}) => {
    await api.contextMenus.onClicked.emit({ menuItemId: menus[0]?.id, frameId: 2, frameUrl: url, pageUrl: url, srcUrl: image, ...info }, { ...tab, ...override });
    await settle();
  };
  await settle();
  await settings(true);
  const popup = (type, extra = {}, sender = {}) => {
    let result;
    api.runtime.onMessage.emit({ type, ...extra }, { id: "oni", url: api.runtime.getURL("src/popup.html"), ...sender }, value => {result = value});
    return result;
  };
  return { tab, win, api, context, popup, port, posted, storage, themes, badges, titles, settings, click, menus, requests, sent, images: () => posted.filter(m => m.type === "image") };
}

for (const family of ["chromium", "firefox"]) {
  test(family + " offers one image action and sends only the chosen frame's pixels on click", async () => {
    const manifest = JSON.parse(source("manifest." + family + ".json"));
    assert.ok(manifest.permissions.includes("contextMenus"));
    const ext = await extension(family === "firefox");
    assert.equal(ext.menus.length, 1);
    assert.equal(ext.menus[0].contexts.join(), "image");
    assert.match(ext.menus[0].title, /Oni/);
    assert.equal(ext.images().length, 0);
    ext.context.pixels = png;
    await ext.click();
    assert.equal(ext.sent[0].frame.frameId, 2);
    assert.equal(ext.requests.length, 0);
    assert.deepEqual(structuredClone(ext.images()), [{
      type: "image", tab: 7, frame: 2, title: "Article", url: "https://reader.example/article", data: png,
    }]);
    await ext.settings(false);
    assert.equal(ext.menus.length, 0);
  });
}

test("Firefox page images encode without accessing a wrapped buffer's constructor", async () => {
  const ext = await extension(true);
  const result = await ext.context.RyokuHelperCore.imagePNG({ naturalWidth: 100, naturalHeight: 100 });
  assert.equal(result, png);
});

test("selection routing follows the active tab and focused window", async () => {
  const { api, tab, win, posted } = await extension();
  const select = async () => {
    api.runtime.onMessage.emit({ type: "ryoku-helper", msg: { type: "selection", text: "sample", url } }, { id: "oni", tab, url });
    await settle();
  };
  const selections = () => posted.filter(m => m.type === "selection");
  tab.active = false;
  await select();
  assert.equal(selections().length, 0, "inactive tab selection was relayed");
  tab.active = true;
  win.focused = false;
  await select();
  assert.equal(selections().length, 0, "unfocused window selection was relayed");
  win.focused = true;
  await select();
  assert.equal(selections().length, 1);
  api.tabs.onActivated.emit({ tabId: tab.id + 1, windowId: win.id });
  assert.equal(posted.at(-1).type, "clear");
  await select();
  api.windows.onFocusChanged.emit(-1);
  assert.equal(posted.at(-1).reason, "focus", "loss of browser focus was not marked");
  api.tabs.onActivated.emit({ tabId: tab.id + 1, windowId: win.id });
  assert.equal(posted.at(-1).type, "clear");
  assert.notEqual(posted.at(-1).reason, "focus", "tab switch after blur must still clear");
  await select();
  api.runtime.onMessage.emit({ type: "ryoku-helper", msg: { type: "clear", reason: "focus" } }, { id: "oni", tab, url });
  assert.equal(posted.at(-1).reason, "focus", "page blur was not marked");
  api.tabs.onUpdated.emit(tab.id, { status: "loading" });
  assert.notEqual(posted.at(-1).reason, "focus", "navigation after blur must still clear");
  await select();
  api.tabs.onRemoved.emit(tab.id);
  assert.equal(posted.at(-1).type, "clear");
});

test("write confirmations report whether their tab is in the background", async () => {
  const { api, tab, posted } = await extension();
  for (const active of [true, false]) {
    tab.active = active;
    api.runtime.onMessage.emit({ type: "ryoku-helper", msg: { type: "done", op: "replace", req: 1, ok: true } }, {id: "oni", tab, url});
    assert.equal(posted.at(-1).background, !active, "write completion lost the tab's visibility");
  }
});

test("a trusted popup can include a previously excluded site", async () => {
  const { popup, posted, settings, tab } = await extension();
  await settings(true, ["reader.example"]);
  const elements = new Map();
  const getElementById = (id) => {
    if (!elements.has(id)) elements.set(id, { toggleAttribute() {}, addEventListener(type, fn) { this[type] = fn; } });
    return elements.get(id);
  };
  const chrome = {
    runtime: { sendMessage: ({ type, ...fields }, callback) => callback(popup(type, fields)) },
    tabs: { query: (_, callback) => callback([tab]) },
    storage: { local: { get: (_, callback) => callback({}) }, onChanged: { addListener() {} } },
  };
  const ctx = vm.createContext({ chrome, document: { getElementById }, URL, setTimeout() {} });
  vm.runInContext(source("src/helper-core.js"), ctx);
  vm.runInContext(source("src/popup.js"), ctx);
  await settle();
  const button = elements.get("exclude");
  assert.equal(button.textContent, "Include again");
  assert.equal(button.disabled, false);
  await button.click();
  assert.deepEqual(structuredClone(posted.at(-1)), { type: "site", origin: "reader.example", off: false });
});

test("missing menu permission leaves the helper settings relay intact", async () => {
  const ext = await extension(false, false);
  await ext.settings(false);
  assert.equal(ext.menus.length, 0);
  assert.equal(ext.images().length, 0);
});

test("private, excluded, stale and forged actions cannot forward images", async () => {
  const ext = await extension();
  await ext.click({}, { incognito: true });
  await ext.click({ menuItemId: "other" });
  await ext.click({ frameUrl: "file:///private" });
  await ext.settings(true, ["reader.example"]);
  await ext.click({ frameUrl: "https://allowed.example/" });
  await ext.settings(true, ["blocked.example"]);
  await ext.click({ frameUrl: "https://blocked.example/" });
  ext.api.runtime.onMessage.emit({type: "ryoku-helper", msg: {type: "image", data: png}}, {id:"oni", tab:ext.tab, url});
  assert.equal(ext.requests.length, 0);
  assert.equal(ext.sent.length, 0);
  ext.context.pixels = png;
  ext.tab.active = false;
  await ext.click();
  ext.tab.active = true;
  const click = ext.click();
  await ext.settings(false);
  await click;
  assert.equal(ext.images().length, 0);
});

test("cross-origin images are fetched only from the clicked URL, anonymously, and scaled", async () => {
  const ext = await extension();
  ext.context.pixels = "cross-origin";
  await ext.click();
  assert.equal(ext.requests.length, 1);
  const [{ url, options }] = ext.requests;
  assert.equal(url, image);
  assert.equal(options.credentials, "omit");
  assert.equal(options.referrerPolicy, "no-referrer");
  assert.equal(options.redirect, "error");
  assert.ok(ext.context.size[0] <= 1600);
  assert.equal(ext.images()[0].data, png);
  assert.ok(!JSON.stringify(ext.images()).includes("secret"));
  await ext.click({srcUrl:"file:///private.png"});
  assert.equal(ext.requests.length, 1);
});

test("unreadable images relay an empty attachment, never a URL or an oversized frame", async () => {
  const ext = await extension();
  ext.context.pixels = "iVBORw0KGgo" + "a".repeat(3 << 20);
  await ext.click();
  assert.equal(ext.images()[0].data, "");
  ext.context.pixels = "cross-origin";
  ext.context.fetch = async () => new Response("not an image");
  await ext.click();
  assert.equal(ext.images()[1].data, "");
});

test("Firefox palette needs no page consent, and only a trusted, enabled popup opens Oni", async () => {
  const granted = [];
  const { api, storage, themes, badges, titles, popup, port, posted, menus, tab } = await extension(true, true, granted);
  const state = () => popup("ryoku-helper-state");
  assert.equal(state().enabled, false);
  assert.equal(state().consent, false);
  assert.equal(badges.at(-1), "•", "missing selection consent did not show an attention dot");
  assert.equal(titles.at(-1), "Allow Oni to read selections");
  assert.equal(menus.length, 0);
  popup("ryoku-compose");
  port.onMessage.emit({colors:{ surface: "#eeeef2", primary: "#4056AB", onSurface: "#101030", error: "red;}", "a;": "#ab1234" }});
  await settle();
  assert.equal(themes[0].colors.toolbar_text, "#101030");
  assert.equal(themes[0].properties.color_scheme, "light");
  assert.equal(storage.ryokuPalette.colors.error, undefined);
  assert.equal(storage.ryokuPalette.colors["a;"], undefined);
  api.storage.onChanged.emit({followTheme:{newValue:false}}, "local");
  await settle();
  assert.equal(themes.at(-1), null);
  granted.push("websiteContent", "browsingActivity");
  await api.permissions.onAdded.emit();
  await settle();
  assert.equal(state().enabled, true);
  assert.equal(badges.at(-1), "");
  assert.equal(titles.at(-1), "Ryoku");
  assert.equal(posted.findLast(m => m.type === "hello").features.includes("field-id"), true);
  assert.equal(menus.length, 1);
  popup("ryoku-compose", {}, {tab});
  popup("ryoku-compose", {}, {url: "https://reader.example/"});
  popup("ryoku-compose", {url, text:"not forwarded"});
  assert.deepEqual(structuredClone(posted.filter(m => m.type === "compose")), [{type: "compose"}]);
  granted.pop();
  await api.permissions.onRemoved.emit();
  await settle();
  assert.equal(state().enabled, false);
  assert.equal(menus.length, 0);
});

test("Chromium keeps palette while paused and never relays selections from excluded top-level sites", async () => {
  const {api, port, popup, settings, posted, tab, storage} = await extension();
  await settings(true, ["reader.example"]);
  api.runtime.onMessage.emit({type:"ryoku-helper", msg:{type:"clear"}}, {id:"oni", tab, url:"https://other.example"});
  api.storage.onChanged.emit({pauseOni:{newValue:true}}, "local");
  port.onMessage.emit({colors:{surface:"#101020",on_surface:"#dedede",primary:"#88aa99"}});
  assert.equal(storage.ryokuPalette.mode, "dark");
  assert.equal(popup("ryoku-helper-state").enabled, false);
  assert.equal(posted.some(m => m.type === "clear"), false);
  api.storage.onChanged.emit({pauseOni:{newValue:false}}, "local");
  assert.equal(popup("ryoku-helper-state").enabled, true);
});
