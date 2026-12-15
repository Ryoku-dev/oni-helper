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
async function extension(firefox = false, withMenus = true) {
  const posted = [], menus = [], requests = [], sent = [];
  const tab = { id: 7, active: true, url, title: "Article" };
  const event = () => ({ addListener(fn) { this.emit = fn; } });
  const method = fn => firefox ? async (...args) => fn(...args) : (...args) => {
    const cb = args.pop();
    cb(fn(...args));
  };
  const port = { onMessage: event(), onDisconnect: event(), postMessage: m => posted.push(m) };
  const api = {
    runtime: { id: "oni", getManifest: () => ({}), onMessage: event(), connectNative: () => port },
    storage: { local: { set() {} } },
    contextMenus: { onClicked: event(), removeAll: method(() => menus.splice(0)), create: m => menus.push(m) },
    tabs: {
      query: method(() => []), get: method(() => tab),
      sendMessage: method((id, msg, frame) => { sent.push({ id, msg, frame }); return context.pixels; }),
    },
  };
  if (!withMenus) delete api.contextMenus;
  const context = vm.createContext({
    [firefox ? "browser" : "chrome"]: api, URL, AbortSignal, Blob, btoa,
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
  await settings(true);
  return { tab, api, context, settings, click, menus, requests, sent, images: () => posted.filter(m => m.type === "image") };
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
