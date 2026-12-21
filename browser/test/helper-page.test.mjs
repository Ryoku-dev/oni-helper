// Oni Helper page script against a small stand-in page: what it reports for
// a text field, that a password field is never read, write-back into the
// chosen field, and that it detaches when the desktop turns it off.
import test from "node:test";
import assert from "node:assert/strict";
import { webcrypto } from "node:crypto";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const src = (f) => readFileSync(new URL("../src/" + f, import.meta.url), "utf8");

class Field {
  constructor(tag, attrs = {}) {
    this.nodeType = 1;
    this.tagName = tag.toUpperCase();
    this.attrs = attrs;
    this.value = attrs.value || "";
    this.selectionStart = 0;
    this.selectionEnd = 0;
    this.isContentEditable = false;
    this.isConnected = true;
    this.form = null;
    this.events = [];
  }
  getAttribute(n) {
    return n in this.attrs ? this.attrs[n] : null;
  }
  closest() {
    return null;
  }
  focus() {}
  setSelectionRange(s, e) {
    this.selectionStart = s;
    this.selectionEnd = e;
  }
  setRangeText(text, s, e) {
    this.value = this.value.slice(0, s) + text + this.value.slice(e);
    this.selectionStart = this.selectionEnd = s + text.length;
  }
  getBoundingClientRect() {
    return { left: 10, top: 20, width: 300, height: 40 };
  }
  dispatchEvent(ev) {
    this.events.push(ev.type);
  }
}

function page(settings) {
  const listeners = new Map();
  const sent = [];
  let onMessage = null;
  const document = {
    activeElement: null,
    visibilityState: "visible",
    hasFocus: () => true,
    title: "Draft",
    documentElement: { lang: "en" },
    body: null,
    adoptedStyleSheets: [],
    addEventListener: (t, f) => listeners.set(t, f),
    removeEventListener: (t) => listeners.delete(t),
    getSelection: () => ({ isCollapsed: true, rangeCount: 0, toString: () => "" }),
    execCommand: () => false,
    querySelectorAll: () => [],
  };
  const window = { devicePixelRatio: 1.5, getSelection: document.getSelection,
    addEventListener: document.addEventListener, removeEventListener: document.removeEventListener };
  window.top = window;
  const chrome = {
    runtime: {
      id: "oni",
      lastError: null,
      sendMessage: (m, cb) => {
        sent.push(m.msg);
        cb && cb();
      },
      onMessage: { addListener: (f) => (onMessage = f) },
    },
    storage: { local: { get: (_k, cb) => cb({ ryokuHelper: settings }), set: (_v, cb) => cb && cb(), remove: (_k, cb) => cb && cb() } },
  };
  const ctx = {
    chrome,
    crypto: webcrypto,
    document,
    window,
    location: { href: "https://example.org/post?token=secret#x", hostname: "example.org" },
    getComputedStyle: (el) => ({ getPropertyValue: () => (el.attrs && el.attrs.style) || "" }),
    InputEvent: class {
      constructor(type) {
        this.type = type;
      }
    },
    setTimeout,
    clearTimeout,
    URL,
    Date,
    Map,
    Set,
    Promise,
    Math,
  };
  ctx.globalThis = ctx;
  vm.createContext(ctx);
  vm.runInContext(src("helper-core.js"), ctx);
  vm.runInContext(src("helper.js"), ctx);
  return {
    ctx,
    document,
    sent,
    fire: (type, ev = {}) => listeners.has(type) && listeners.get(type)(Object.assign({ isTrusted: true, button: 0, target: document.activeElement }, ev)),
    listening: () => listeners.size,
    deliver: (...args) => onMessage(...args),
  };
}

const settle = () => new Promise((r) => setTimeout(r, 220));
// Settings come from storage asynchronously.
const ready = async (settings) => {
  const p = page(settings);
  await new Promise((r) => setTimeout(r, 0));
  return p;
};

test("selection needs a trusted gesture and clears when the page hides", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = new Field("textarea", { value: "sample" });
  p.document.activeElement = area;
  area.setSelectionRange(0, 6);
  p.fire("select");
  await settle();
  assert.equal(p.sent.length, 0, "selection without a gesture was reported");
  p.fire("mouseup", { isTrusted: false });
  await settle();
  assert.equal(p.sent.length, 0, "untrusted mouseup was accepted");
  p.fire("mouseup");
  await settle();
  p.document.visibilityState = "hidden";
  p.fire("visibilitychange");
  assert.deepEqual(p.sent.map(m => m.type), ["selection", "clear"]);
});

test("selection clears when the page loses focus but remains visible", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = new Field("textarea", { value: "example" });
  p.document.activeElement = area;
  area.setSelectionRange(0, 7);
  p.fire("mouseup");
  await settle();
  p.document.hasFocus = () => false;
  p.fire("blur");
  assert.deepEqual(p.sent.map(m => m.type), ["selection", "clear"], "focus loss did not clear the selection");
});

test("a selection in a text field is reported in write mode, and written back", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  assert.ok(p.listening() > 0, "listens while on");
  const area = new Field("textarea", { value: "" });
  area.value = "the quick brown fox";
  area.setSelectionRange(4, 9);
  p.document.activeElement = area;
  p.fire("focusin");
  p.fire("mouseup", { clientX: 120, clientY: 44 });
  await settle();
  const sel = p.sent.find((m) => m.type === "selection");
  assert.ok(sel, "selection sent");
  assert.equal(sel.text, "quick");
  assert.equal(sel.mode, "write");
  assert.equal(sel.editable, true);
  assert.deepEqual([sel.point.x, sel.point.y], [120, 44]);
  assert.equal(sel.dpr, 1.5);

  assert.ok(sel.field, "selection has a field identity");
  const other = new Field("textarea", { value: "notes" });
  p.document.activeElement = other;
  other.setSelectionRange(0, 5);
  p.fire("mouseup");
  await settle();
  p.deliver({ type: "ryoku-helper", msg: { type: "replace", frame: 0, field: sel.field, text: "slow", expect: "quick", req: "r1" } });
  assert.equal(other.value, "notes");
  assert.equal(area.value, "the slow brown fox");
  assert.ok(area.events.includes("input"), "the page hears an input event");
  const done = p.sent.find((m) => m.type === "done");
  assert.deepEqual({ ok: done.ok, op: done.op, req: done.req }, { ok: true, op: "replace", req: "r1" });

  // Undo puts the original back.
  p.deliver({ type: "ryoku-helper", msg: { type: "undo", frame: 0, field: sel.field, text: "quick", expect: "slow", req: "r2" } });
  assert.equal(area.value, "the quick brown fox");
});

test("the first page press clears the pill even if the page retains the selection", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const node = { nodeType: 3, parentElement: new Field("p"), textContent: "same same" };
  const range = {
    commonAncestorContainer: node, startContainer: node, startOffset: 0,
    cloneRange: () => ({ ...range }),
    getBoundingClientRect: () => node.parentElement.getBoundingClientRect(),
  };
  p.ctx.window.getSelection = () => ({
    isCollapsed: false, rangeCount: 1, getRangeAt: () => range,
    toString: () => node.textContent.slice(range.startOffset, range.startOffset + 4),
  });
  p.fire("mouseup");
  await settle();
  p.fire("mousedown");
  assert.deepEqual(p.sent.map((m) => m.type), ["selection", "clear"]);
  p.fire("mouseup");
  p.fire("selectionchange");
  await settle();
  assert.equal(p.sent.length, 2, "the retained selection reopened the pill");

  // A different occurrence of the same word is a new selection.
  p.fire("mousedown");
  range.startOffset = 5;
  p.fire("mouseup");
  await settle();
  assert.deepEqual(p.sent.map((m) => m.type), ["selection", "clear", "selection"]);
});

test("a desktop dismissal survives delayed selection events until a fresh selection", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = new Field("textarea", { value: "example" });
  p.document.activeElement = area;
  area.setSelectionRange(0, 7);
  p.fire("mouseup");
  await settle();
  p.deliver({ type: "ryoku-helper", msg: { type: "dismiss" } });
  p.fire("selectionchange");
  await settle();
  assert.deepEqual(p.sent.map((m) => m.type), ["selection"]);
  area.setSelectionRange(0, 0);
  p.fire("selectionchange");
  await settle();
  area.setSelectionRange(1, 7);
  p.fire("keydown", { key: "ArrowRight", shiftKey: true });
  await settle();
  assert.deepEqual(p.sent.map((m) => m.type), ["selection", "selection"]);
});

test("only the extension can read the chosen image from the current, enabled page", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const image = { src: "https://example.org/low", currentSrc: "https://example.org/hi", complete: true, naturalWidth: 300 };
  p.document.images = [image];
  const encoded = [], replies = [];
  p.ctx.RyokuHelperCore.imagePNG = async img => { encoded.push(img); return "pixels"; };
  const request = (override = {}, id = "oni") => p.deliver({
    type: "ryoku-image", page: p.ctx.location.href, src: image.currentSrc, ...override,
  }, { id }, reply => replies.push(reply));
  request({}, "another-extension");
  request({ page: "https://example.org/old" });
  request({ src: image.src });
  assert.equal(encoded.length, 0);
  assert.equal(request(), true);
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(replies, ["pixels"]);
  p.deliver({ type: "ryoku-helper-settings", enabled: false });
  request();
  assert.deepEqual(encoded, [image]);
  assert.deepEqual(p.sent, []);
});

test("a password field is never read", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  assert.ok(p.listening() > 0);
  for (const field of [new Field("input", { type: "password" }), new Field("input", { type: "text", autocomplete: "one-time-code" }), new Field("input", { type: "text", style: "disc" })]) {
    field.value = "hunter2";
    field.setSelectionRange(0, 7);
    p.document.activeElement = field;
    p.fire("mouseup", { clientX: 1, clientY: 1 });
    await settle();
  }
  assert.equal(p.sent.filter((m) => m.type === "selection").length, 0);
  // Nor written into.
  p.deliver({ type: "ryoku-helper", msg: { type: "insert", frame: 0, field: "unknown", text: "x", expect: "", req: "r" } });
  const done = p.sent.find((m) => m.type === "done");
  assert.equal(done.ok, false);
  assert.equal(p.document.activeElement.value, "hunter2");
});

test("dormant while off, and on the site's off list", async () => {
  assert.equal((await ready({ enabled: false })).listening(), 0);
  assert.equal((await ready({ enabled: true, disabledSites: ["example.org"] })).listening(), 0);
  const p = await ready({ enabled: true, disabledSites: [] });
  assert.ok(p.listening() > 0);
  p.deliver({ type: "ryoku-helper-settings", enabled: false, disabledSites: [] });
  assert.equal(p.listening(), 0, "detaches when turned off");
  p.deliver({ type: "ryoku-helper-settings", enabled: true, disabledSites: ["org"] });
  assert.equal(p.listening(), 0, "a parent domain on the list covers the site");
});
