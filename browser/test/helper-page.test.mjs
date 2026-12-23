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
    NodeFilter: { SHOW_TEXT: 4 },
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
    field: (tag, attrs) => Object.assign(new Field(tag, attrs), { ownerDocument: document }),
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

function drag(p, field, start, end, event) {
  p.fire("mousedown");
  p.document.activeElement = field;
  field.setSelectionRange(start, end);
  p.fire("mouseup", event);
}

function edit(p, field, type, text, expect) {
  p.deliver({ type: "ryoku-helper", msg: { type, frame: 0, field, text, expect, req: "edit" } });
  return p.sent.at(-1);
}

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
  area.setSelectionRange(0, 0);
  drag(p, area, 0, 6);
  await settle();
  p.document.visibilityState = "hidden";
  p.fire("visibilitychange");
  assert.deepEqual(p.sent.map(m => m.type), ["selection", "clear"]);
});

test("selection clears when the page loses focus but remains visible", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = p.field("textarea", { value: "example" });
  drag(p, area, 0, 7);
  await settle();
  p.document.hasFocus = () => false;
  p.fire("blur");
  assert.deepEqual(p.sent.map(m => m.type), ["selection", "clear"], "focus loss did not clear the selection");
  assert.equal(p.sent[1].reason, "focus", "focus handoff did not survive blur");
});

test("a selection in a text field is reported in write mode, and written back", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  assert.ok(p.listening() > 0, "listens while on");
  const area = p.field("textarea", { value: "the quick brown fox" });
  drag(p, area, 4, 9, { clientX: 120, clientY: 44 });
  await settle();
  const sel = p.sent.find((m) => m.type === "selection");
  assert.ok(sel, "selection sent");
  assert.equal(sel.text, "quick");
  assert.equal(sel.mode, "write");
  assert.equal(sel.editable, true);
  assert.deepEqual([sel.point.x, sel.point.y], [120, 44]);
  assert.equal(sel.dpr, 1.5);

  assert.ok(sel.field, "selection has a field identity");
  const other = p.field("textarea", { value: "notes" });
  drag(p, other, 0, 5);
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

test("a shifted textarea selection survives unrelated page changes", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = p.field("textarea", { value: "the quick brown fox" });
  drag(p, area, 4, 9);
  await settle();
  const { field } = p.sent[0];
  area.value = "A note: the quick brown fox";
  p.ctx.location.href = "https://example.org/post?view=compact#draft";
  p.document.body = { textContent: "New sidebar" };
  assert.equal(edit(p, field, "replace", "slow", "quick").ok, true, "same-document edits lost the original field");
  assert.equal(area.value, "A note: the slow brown fox");
  assert.equal(edit(p, field, "undo", "quick", "slow").ok, true);
  assert.equal(area.value, "A note: the quick brown fox");
});

test("a changed field does not use ambiguous selection context", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const sentence = "a".repeat(48) + "quick" + "b".repeat(48);
  const area = p.field("textarea", { value: sentence });
  drag(p, area, 48, 53);
  await settle();
  const { field } = p.sent[0];
  area.value = sentence + sentence;
  assert.equal(edit(p, field, "replace", "slow", "quick").reason, "changed", "ambiguous context was accepted");
  assert.equal(area.value, sentence + sentence);
});

test("a field ID cannot cross documents or paths", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = p.field("textarea", { value: "quick" });
  drag(p, area, 0, 5);
  await settle();
  const { field } = p.sent[0];
  area.ownerDocument = {};
  assert.equal(edit(p, field, "replace", "slow", "quick").reason, "nofield", "a field moved to another document was writable");
  area.ownerDocument = p.document;
  p.ctx.location.href = "https://example.org/other";
  assert.equal(edit(p, field, "replace", "slow", "quick").reason, "nofield");
  assert.equal(area.value, "quick");
});

test("an active text input uses native insertion before falling back", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const input = p.field("input", { type: "text", value: "the quick fox" });
  drag(p, input, 4, 9);
  await settle();
  const { field } = p.sent[0];
  const commands = [];
  p.document.execCommand = (command, _ui, text) => {
    commands.push([command, p.document.activeElement, input.selectionStart, input.selectionEnd, text]);
    input.setRangeText(text, input.selectionStart, input.selectionEnd);
    return true;
  };
  assert.equal(edit(p, field, "insert", " and slow", "quick").ok, true);
  assert.deepEqual(commands, [["insertText", input, 9, 9, " and slow"]], "active input did not use native insertion");
  assert.equal(input.value, "the quick and slow fox");
  assert.deepEqual(input.events, []);
  p.document.execCommand = () => false;
  assert.equal(edit(p, field, "undo", "", " and slow").ok, true);
  assert.equal(input.value, "the quick fox");
  assert.deepEqual(input.events, ["input"]);
});

test("focus changes do not retarget an input write", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const input = p.field("input", { type: "text", value: "quick" });
  const other = p.field("input", { type: "text", value: "notes" });
  drag(p, input, 0, 5);
  await settle();
  const { field } = p.sent[0];
  p.document.activeElement = other;
  let focused = 0;
  input.focus = () => { focused++; p.document.activeElement = other; };
  p.document.execCommand = () => assert.fail("native editing ran on another field");
  assert.equal(edit(p, field, "replace", "slow", "quick").ok, true);
  assert.equal(focused, 1, "the original field was not offered focus");
  assert.equal(input.value, "slow");
  assert.equal(other.value, "notes");
  assert.deepEqual(input.events, ["input"]);

  input.value = "quick";
  input.focus = () => { p.document.activeElement = input; input.value = "new draft"; };
  assert.equal(edit(p, field, "replace", "slow", "quick").reason, "changed");
  assert.equal(input.value, "new draft");
});

test("contenteditable Undo follows its live range after an ordinary edit", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const editor = p.field("div");
  const node = { nodeType: 3, parentElement: editor, nodeValue: "A quick note." };
  const ranges = [];
  function makeRange(start = 0, end = 0) {
    const range = {
      commonAncestorContainer: node, startContainer: node, endContainer: node,
      startOffset: start, endOffset: end,
      get collapsed() { return this.startOffset === this.endOffset; },
      cloneRange() { return makeRange(this.startOffset, this.endOffset); },
      selectNodeContents() { this.startOffset = 0; this.endOffset = node.nodeValue.length; },
      setStart(_node, offset) { this.startOffset = offset; },
      setEnd(_node, offset) { this.endOffset = offset; },
      toString() { return node.nodeValue.slice(this.startOffset, this.endOffset); },
      getBoundingClientRect: () => editor.getBoundingClientRect(),
    };
    ranges.push(range);
    return range;
  }
  editor.isContentEditable = true;
  editor.contains = (el) => el === node || el === editor;
  Object.defineProperty(editor, "textContent", { get: () => node.nodeValue });
  p.document.activeElement = editor;
  let current = makeRange();
  const selected = {
    get isCollapsed() { return current.collapsed; },
    rangeCount: 1,
    getRangeAt: () => current,
    removeAllRanges() {},
    addRange: (range) => { current = range; },
    toString: () => current.toString(),
  };
  p.ctx.window.getSelection = () => selected;
  p.document.createRange = () => makeRange();
  let walks = 0;
  p.document.createTreeWalker = () => {
    let next = node;
    walks++;
    return { nextNode() { const item = next; next = null; return item; } };
  };
  p.document.execCommand = (_command, _ui, text) => {
    const { startOffset, endOffset } = current;
    node.nodeValue = node.nodeValue.slice(0, startOffset) + text + node.nodeValue.slice(endOffset);
    current = makeRange(startOffset + text.length, startOffset + text.length);
    return true;
  };
  p.fire("mousedown");
  current = makeRange(2, 7);
  p.fire("mouseup");
  await settle();
  const { field } = p.sent[0];
  assert.equal(edit(p, field, "replace", "brief", "quick").ok, true);
  assert.equal(node.nodeValue, "A brief note.");

  // Inserting text before a range moves both of its boundaries.
  node.nodeValue = "Draft: " + node.nodeValue;
  for (const range of ranges) {
    if (range.startOffset > 0) range.startOffset += 7;
    if (range.endOffset > 0) range.endOffset += 7;
  }
  const walksBeforeUndo = walks;
  assert.equal(edit(p, field, "undo", "quick", "brief").ok, true);
  assert.equal(node.nodeValue, "Draft: A quick note.");
  assert.equal(walks, walksBeforeUndo, "undo searched the editor instead of using the live range");

  assert.equal(edit(p, field, "replace", "brief", "quick").ok, true);
  node.nodeValue = "Draft: A short note.";
  assert.equal(edit(p, field, "undo", "quick", "brief").reason, "changed");
  assert.equal(node.nodeValue, "Draft: A short note.");
});

test("a mouse selection must change during the gesture and stay stable until reporting", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = p.field("textarea", { value: "quick brown fox" });
  p.document.activeElement = area;
  area.setSelectionRange(0, 5);
  p.fire("mousedown");
  p.fire("mouseup");
  await settle();
  const unchanged = p.sent.length;

  drag(p, area, 6, 11);
  area.setSelectionRange(12, 15);
  await settle();
  const changedAfterUp = p.sent.length - unchanged;

  drag(p, area, 6, 11);
  area.setSelectionRange(12, 15);
  p.fire("selectionchange");
  area.setSelectionRange(6, 11);
  p.fire("selectionchange");
  await settle();
  assert.deepEqual([unchanged, changedAfterUp, p.sent.length - unchanged - changedAfterUp],
    [0, 0, 0], "unchanged or later selections were reported");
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
    isCollapsed: range.startOffset < 0, rangeCount: 1, getRangeAt: () => range,
    toString: () => node.textContent.slice(range.startOffset, range.startOffset + 4),
  });
  range.startOffset = -1;
  p.fire("mousedown");
  range.startOffset = 0;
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
  const area = p.field("textarea", { value: "example" });
  drag(p, area, 0, 7);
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
    drag(p, field, 0, 7, { clientX: 1, clientY: 1 });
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

test("the same text selected again after a dismiss shows the pill again", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = p.field("textarea", { value: "one paragraph of text" });
  drag(p, area, 0, 21);
  await settle();
  p.deliver({ type: "ryoku-helper", msg: { type: "dismiss" } });
  // A plain click that leaves the highlight in place sends nothing.
  p.fire("mousedown");
  p.fire("mouseup", { detail: 1, clientX: 10, clientY: 10 });
  p.fire("selectionchange");
  await settle();
  assert.deepEqual(p.sent.map((m) => m.type), ["selection"], "a click on the highlight reopened the pill");
  // A triple click lands on the same paragraph: that is a new selection.
  p.fire("mousedown", { detail: 3, clientX: 10, clientY: 10 });
  p.fire("mouseup", { detail: 3, clientX: 10, clientY: 10 });
  await settle();
  assert.deepEqual(p.sent.map((m) => m.type), ["selection", "selection"], "the same paragraph did not show the pill");
  // So does a drag that ends on the same text.
  p.deliver({ type: "ryoku-helper", msg: { type: "dismiss" } });
  p.fire("mousedown", { clientX: 10, clientY: 10 });
  p.fire("mouseup", { detail: 1, clientX: 90, clientY: 10 });
  await settle();
  assert.deepEqual(p.sent.map((m) => m.type), ["selection", "selection", "selection"]);
});

test("the same selection is handed back for the shortcut when the page regains focus", async () => {
  const p = await ready({ enabled: true, disabledSites: [] });
  const area = p.field("textarea", { value: "example text" });
  drag(p, area, 0, 7);
  await settle();
  p.fire("blur");
  assert.deepEqual(p.sent.map((m) => m.type), ["selection", "clear"]);
  p.fire("focus");
  assert.deepEqual(p.sent.map((m) => m.type), ["selection", "clear", "selection"]);
  const back = p.sent.at(-1);
  assert.equal(back.cache, true, "the shortcut copy asked for a pill");
  assert.equal(back.text, "example");
  assert.equal(p.sent[0].cache, false);
  // Nothing is handed back when the highlight changed while away.
  p.fire("blur");
  area.setSelectionRange(1, 4);
  p.fire("focus");
  p.fire("focus");
  assert.equal(p.sent.filter((m) => m.type === "selection").length, 2);
});
