// Oni Helper content script. Senses the selection and does the two acts that
// must happen inside the page: writing an accepted answer into the field the
// person chose, and painting highlights. It draws no other UI; the desktop
// shell draws the helper. Injected only while Oni Helper is on, and it
// detaches itself the moment the desktop says it is off.
//
// It never reads, measures or writes a password or other secret field, never
// sends input values as page text, and adds nothing the page can see except
// the highlights the person asked for.
(function () {
  "use strict";
  if (globalThis.__ryokuHelper) {
    globalThis.__ryokuHelper.refresh();
    return;
  }
  const api = globalThis.browser || globalThis.chrome;
  const core = globalThis.RyokuHelperCore;
  if (!api || !core || !core.pageAllowed(location.href)) return;

  const call = (obj, name, ...args) => core.call(api, obj, name, ...args);
  const HL_NAME = "ryoku-oni";
  const HL_KEY = `ryokuHL:${core.scrubURL(location.href)}`;
  const POINT_FRESH_MS = 800;
  const SETTLE_MS = 160;

  let active = false;
  let disabledSites = [];
  let lastUp = null; // {x, y, t}: the last pointer-up, viewport CSS px
  let dragging = false;
  let beforeDrag = null;
  let downAt = null; // {x, y}: where the pointer went down
  let afterDrag = null;
  let gesture = 0;
  let selectAll = false; // Ctrl/Cmd+A made the selection: no pill for it
  let timer = 0;
  let reported = false; // whether the desktop still owns this selection
  let kept = null; // the selection a blur dropped, to give the shortcut back on focus
  let sel = null; // {text, range, field, start, end, kind}
  const writeSources = new Map();
  let lastEdit = null;
  let hlRanges = []; // ranges painted with the Highlight API
  let hlMarks = []; // <mark> elements when the API is missing
  let hlSheet = null;

  function send(msg) {
    try {
      call(api.runtime, "sendMessage", { type: "ryoku-helper", msg }).catch(() => {});
    } catch {
      // extension reloaded underneath the page: stop quietly
      detach();
    }
  }

  // describe turns an element into the plain shape core.fieldKind reads.
  function describe(el) {
    if (!el || el.nodeType !== 1) return null;
    let textSecurity = "";
    try {
      const cs = getComputedStyle(el);
      textSecurity = cs.getPropertyValue("-webkit-text-security") || "";
    } catch {
      // detached element
    }
    const form = el.form || (el.closest && el.closest("form"));
    const inSecretForm =
      !!form &&
      (form.getAttribute("autocomplete") || "").toLowerCase() === "off" &&
      !!form.querySelector('input[type="password"]');
    return {
      tag: el.tagName,
      type: el.getAttribute("type") || "",
      autocomplete: el.getAttribute("autocomplete") || "",
      textSecurity,
      editable: !!el.isContentEditable,
      inSecretForm,
    };
  }

  // editableRoot returns the field element for el: the input/textarea itself,
  // or the outermost contenteditable host.
  function editableRoot(el) {
    if (!el || el.nodeType !== 1) return null;
    const tag = el.tagName.toLowerCase();
    if (tag === "input" || tag === "textarea") return el;
    if (!el.isContentEditable) return null;
    let root = el;
    while (root.parentElement && root.parentElement.isContentEditable) root = root.parentElement;
    return root;
  }

  function kindOf(el) {
    return el ? core.fieldKind(describe(el)) : "none";
  }

  // secretInside is true when a range touches a secret field; its text is
  // then never read.
  function secretInside(range) {
    const node = range.commonAncestorContainer;
    const el = node.nodeType === 1 ? node : node.parentElement;
    if (!el) return false;
    if (kindOf(editableRoot(el)) === "secret") return true;
    if (el.querySelectorAll) {
      for (const f of el.querySelectorAll("input,textarea,[contenteditable]")) {
        if (range.intersectsNode(f) && kindOf(f) === "secret") return true;
      }
    }
    return false;
  }

  // frameOffset adds the offsets of same-origin parent frames so a rect is in
  // the top viewport. Cross-origin parents stop the walk; the desktop's
  // pointer calibration then absorbs the frame's offset.
  function frameOffset() {
    let x = 0;
    let y = 0;
    let w = window;
    try {
      while (w !== w.top && w.frameElement) {
        const r = w.frameElement.getBoundingClientRect();
        const cs = w.parent.getComputedStyle(w.frameElement);
        x += r.left + (parseFloat(cs.borderLeftWidth) || 0) + (parseFloat(cs.paddingLeft) || 0);
        y += r.top + (parseFloat(cs.borderTopWidth) || 0) + (parseFloat(cs.paddingTop) || 0);
        w = w.parent;
      }
    } catch {
      // cross-origin parent
    }
    return { x, y };
  }

  function rectOf(r, off) {
    if (!r || (!r.width && !r.height)) return null;
    return { x: r.left + off.x, y: r.top + off.y, w: r.width, h: r.height };
  }

  // readSelection captures what is selected now, or null.
  function readSelection() {
    const ae = document.activeElement;
    const field = editableRoot(ae);
    const kind = kindOf(field);
    if (kind === "secret") return null;
    if (field && (kind === "input" || kind === "textarea")) {
      let start, end;
      try {
        start = field.selectionStart;
        end = field.selectionEnd;
      } catch {
        return null;
      }
      if (typeof start !== "number" || end <= start) return null;
      return { text: field.value.slice(start, end), range: null, field, start, end, kind, rect: field.getBoundingClientRect() };
    }
    const s = window.getSelection();
    if (!s || s.isCollapsed || s.rangeCount === 0) return null;
    const range = s.getRangeAt(0);
    if (secretInside(range)) return null;
    const text = s.toString();
    if (!text.trim()) return null;
    const node = range.commonAncestorContainer;
    const owner = editableRoot(node.nodeType === 1 ? node : node.parentElement);
    const ownerKind = kindOf(owner);
    if (ownerKind === "secret") return null;
    return {
      text,
      range: range.cloneRange(),
      bounds: rangeBounds(range),
      field: ownerKind === "contenteditable" ? owner : null,
      start: 0,
      end: 0,
      kind: ownerKind === "contenteditable" ? ownerKind : "none",
      rect: range.getBoundingClientRect(),
    };
  }

  function rangeBounds(range) {
    return [range.startContainer, range.startOffset, range.endContainer, range.endOffset];
  }

  function sameBounds(a = [], b = []) {
    return a.length === b.length && a.every((value, i) => value === b[i]);
  }

  function sameSelection(a, b) {
    return !!a && !!b && a.text === b.text && a.field === b.field &&
      a.start === b.start && a.end === b.end && sameBounds(a.bounds, b.bounds);
  }

  // A page press can leave the selection intact. Keep its position until
  // the selection changes so a delayed selectionchange cannot reopen Oni.
  function clearReported() {
    if (!reported) return;
    reported = false;
    send({ type: "clear" });
  }

  function report() {
    timer = 0;
    if (!active || dragging || document.visibilityState === "hidden" || !document.hasFocus()) return;
    const freshGesture = Date.now() - gesture < POINT_FRESH_MS;
    gesture = 0;
    const mouse = afterDrag;
    afterDrag = null;
    if (!freshGesture && !reported) return;
    const now = readSelection();
    const allowed = freshGesture && (!mouse || sameSelection(mouse, now));
    if (!now) {
      clearReported();
      sel = null;
      return;
    }
    if (sameSelection(sel, now)) return;
    if (!allowed || selectAll) {
      sel = null;
      return clearReported();
    }
    sel = now;
    reported = true;
    announce(now, false);
  }

  // Tell the desktop about a selection. With cache set it is for the shortcut
  // only: no pill, as the person has not just selected it.
  function announce(now, cache) {
    let field = "";
    if (core.writable(now.kind)) {
      field = Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-");
      writeSources.set(field, { ...now, page: core.scrubURL(location.href), value: now.range ? undefined : now.field.value });
      if (writeSources.size > 32) writeSources.delete(writeSources.keys().next().value);
    }
    const off = frameOffset();
    const fresh = !cache && lastUp && Date.now() - lastUp.t < POINT_FRESH_MS;
    send({
      type: "selection",
      cache,
      text: now.text,
      rect: rectOf(now.rect, off),
      point: fresh ? { x: lastUp.x + off.x, y: lastUp.y + off.y } : null,
      dpr: window.devicePixelRatio || 1,
      mode: core.writable(now.kind) ? "write" : "read",
      editable: !!field,
      field,
      url: location.href,
      title: document.title,
    });
  }

  function schedule() {
    if (!active) return;
    clearTimeout(timer);
    timer = setTimeout(report, SETTLE_MS);
  }

  function onDown(e) {
    if (!e.isTrusted) return;
    clearReported();
    if (e.button === 0) {
      dragging = true;
      gesture = 0;
      lastUp = afterDrag = null;
      beforeDrag = readSelection();
      downAt = { x: e.clientX, y: e.clientY };
      selectAll = false;
    }
  }
  function onUp(e) {
    if (!e.isTrusted || e.button !== 0 || !dragging) return;
    dragging = false;
    const now = readSelection();
    // A double or triple click, or a drag, that lands on the text still
    // highlighted from before is a new selection: only a plain click is not.
    const again = e.detail >= 2 || (downAt && Math.hypot(e.clientX - downAt.x, e.clientY - downAt.y) >= 4);
    const changed = now && (again || !sameSelection(beforeDrag, now));
    beforeDrag = downAt = null;
    if (!changed) return;
    if (again) sel = null;
    afterDrag = now;
    gesture = Date.now();
    lastUp = { x: e.clientX, y: e.clientY, t: gesture };
    schedule();
  }
  function onSelectionChange() {
    if (afterDrag && !sameSelection(afterDrag, readSelection())) {
      afterDrag = null;
      gesture = 0;
    }
    schedule();
  }
  function onKeyDown(e) {
    if (!e.isTrusted) return;
    if ((e.ctrlKey || e.metaKey) && (e.key === "a" || e.key === "A")) selectAll = true;
    else if (e.shiftKey && /^(Arrow(Left|Right|Up|Down)|Home|End|Page(Up|Down))$/.test(e.key)) {
      selectAll = false;
      gesture = Date.now();
      lastUp = afterDrag = null;
      schedule();
    } else if (e.key === "Escape") {
      clearReported();
    }
  }

  function clearVisibleSelection(focus = false) {
    clearTimeout(timer);
    gesture = 0;
    lastUp = beforeDrag = afterDrag = null;
    dragging = false;
    sel = null;
    if (focus) {
      if (reported) send({ type: "clear", reason: "focus" });
    } else clearReported();
  }

  function onVisibility() {
    if (document.visibilityState === "hidden") clearVisibleSelection();
  }

  function onBlur(e) {
    if (!e.isTrusted) return;
    kept = sel;
    clearVisibleSelection(true);
  }
  // The desktop drops its shortcut cache on a focus handoff. Back in the
  // page with the same text still highlighted, hand it over again.
  function onFocus(e) {
    const was = kept;
    kept = null;
    if (!e.isTrusted || !active || !was || dragging || document.visibilityState === "hidden") return;
    const now = readSelection();
    if (!now || selectAll || !sameSelection(was, now)) return;
    sel = now;
    announce(now, true);
  }
  const pageExit = () => clearVisibleSelection();
  const listeners = [
    ["mousedown", onDown],
    ["mouseup", onUp],
    ["selectionchange", onSelectionChange],
    ["select", onSelectionChange],
    ["keydown", onKeyDown],
    ["visibilitychange", onVisibility],
  ];

  function attach() {
    if (active) return;
    active = true;
    for (const [t, f] of listeners) document.addEventListener(t, f, { capture: true, passive: true });
    window.addEventListener("blur", onBlur);
    window.addEventListener("focus", onFocus);
    window.addEventListener("pagehide", pageExit);
    restoreHighlights();
  }

  function detach() {
    if (!active) return;
    active = false;
    for (const [t, f] of listeners) document.removeEventListener(t, f, { capture: true });
    window.removeEventListener("blur", onBlur);
    window.removeEventListener("focus", onFocus);
    window.removeEventListener("pagehide", pageExit);
    clearVisibleSelection();
    writeSources.clear();
    lastEdit = null;
    paintClear(false);
  }

  function apply(s) {
    disabledSites = s.disabledSites;
    if (s.enabled && !core.siteOff(location.hostname, disabledSites)) attach();
    else detach();
  }

  // --- write-back ---------------------------------------------------------

  function execInsert(text) {
    try {
      if (document.execCommand("insertText", false, text)) return true;
    } catch {
      // not supported here
    }
    return false;
  }

  function uniqueIndex(value, text) {
    const at = value.indexOf(text);
    return at === value.lastIndexOf(text) ? at : -1;
  }

  function fieldStart(source, value) {
    if (value === source.value) return source.start;
    const { exact, prefix, suffix } = core.quoteAnchor(source.value, source.start, source.end);
    const context = prefix + exact + suffix;
    // An offset alone is not enough after the field changes. Require the same
    // context to identify exactly one occurrence before and after the change.
    if ((!prefix && !suffix) || uniqueIndex(source.value, context) < 0) return -1;
    const at = uniqueIndex(value, context);
    return at < 0 ? -1 : at + prefix.length;
  }

  function notifyInput(el, text) {
    el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: text }));
  }

  function editTextField(source, msg, undo) {
    const el = source.field;
    const value = el.value;
    const start = undo ? lastEdit.start : fieldStart(source, value);
    const end = start + msg.expect.length;
    if (start < 0 || value.slice(start, end) !== msg.expect || (undo && value !== lastEdit.value)) return "changed";
    const at = msg.type === "insert" ? end : start;
    if (document.activeElement !== el) el.focus();
    const reason = fieldProblem(source);
    if (reason) return reason;
    if (el.value !== value) return "changed";

    let native = false;
    if (document.activeElement === el) {
      el.setSelectionRange(at, end);
      if (el.selectionStart === at && el.selectionEnd === end && document.activeElement === el) native = execInsert(msg.text);
    }
    if (!native) {
      if (el.value !== value) return "changed";
      const reason = fieldProblem(source);
      if (reason) return reason;
      el.setRangeText(msg.text, at, end, "end");
    }
    // Native editing can run synchronous input handlers. Only remember Undo
    // when the value contains exactly the edit Oni requested.
    const edited = value.slice(0, at) + msg.text + value.slice(end);
    lastEdit = !undo && el.value === edited ? { field: msg.field, start: at, text: msg.text, value: edited } : null;
    if (!native) notifyInput(el, msg.text);
    return "";
  }

  function rangeBeforeCaret(el, selection, start, text) {
    if (!selection.isCollapsed || selection.rangeCount !== 1) return null;
    const range = selection.getRangeAt(0).cloneRange();
    const { startContainer: node, startOffset: end } = range;
    if (node.nodeType !== 3 || end < text.length || !el.contains(node)) return null;
    range.setStart(node, end - text.length);
    return range.toString() === text && offsetIn(el, range) === start ? range : null;
  }

  function editContent(source, msg, undo) {
    const el = source.field;
    el.focus();
    const reason = fieldProblem(source);
    if (reason) return reason;
    if (editableRoot(document.activeElement) !== el) return "nofield";
    const original = undo ? lastEdit.range : source.range;
    const range = original?.cloneRange();
    if (!range || !el.contains(range.commonAncestorContainer) || range.toString() !== msg.expect || secretInside(range)) return "changed";
    if (msg.type === "insert") range.collapse(false);
    const start = undo ? 0 : offsetIn(el, range);
    const before = undo ? "" : el.textContent;
    const expected = range.toString();
    const bounds = rangeBounds(range);
    const s = window.getSelection();
    s.removeAllRanges();
    s.addRange(range);
    const canEdit = () => !fieldProblem(source) && editableRoot(document.activeElement) === el &&
      s.rangeCount === 1 && sameBounds(bounds, rangeBounds(s.getRangeAt(0))) &&
      range.toString() === expected && !secretInside(range);
    if (!canEdit()) return "changed";

    let inserted = null;
    const native = execInsert(msg.text);
    if (native) {
      // A flat offset could include unrelated markup between text nodes.
      // Bind Undo to the text at the native caret, or leave it unavailable.
      if (!undo && el.textContent === before.slice(0, start) + msg.text + before.slice(start + expected.length)) {
        inserted = rangeBeforeCaret(el, s, start, msg.text);
      }
    } else {
      if (!canEdit()) return "changed";
      const node = document.createTextNode(msg.text);
      range.deleteContents();
      range.insertNode(node);
      inserted = document.createRange();
      inserted.selectNodeContents(node);
    }
    lastEdit = !undo && inserted ? { field: msg.field, text: msg.text, range: inserted } : null;
    if (!native) notifyInput(el, msg.text);
    return "";
  }

  // textNodes flattens the text of root with each node's start offset.
  function textNodes(root) {
    const out = [];
    let flat = "";
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      out.push({ node: n, at: flat.length });
      flat += n.nodeValue;
    }
    return { nodes: out, flat };
  }

  function rangeAt(nodes, start, end) {
    const r = document.createRange();
    let set = 0;
    for (let i = 0; i < nodes.length; i++) {
      const { node, at } = nodes[i];
      const len = node.nodeValue.length;
      if (!(set & 1) && start >= at && start <= at + len) {
        r.setStart(node, start - at);
        set |= 1;
      }
      if (set & 1 && end >= at && end <= at + len) {
        r.setEnd(node, end - at);
        set |= 2;
        break;
      }
    }
    return set === 3 ? r : null;
  }

  function offsetIn(root, range) {
    const pre = document.createRange();
    pre.selectNodeContents(root);
    try {
      pre.setEnd(range.startContainer, range.startOffset);
    } catch {
      return 0;
    }
    return pre.toString().length;
  }

  function fieldProblem(source) {
    const el = source?.field;
    if (!el?.isConnected || el.ownerDocument !== document || source.page !== core.scrubURL(location.href)) return "nofield";
    const kind = kindOf(el);
    if (kind === "secret") return "secret";
    if (kind !== source.kind || el.disabled || el.readOnly) return "nofield";
    return kind !== "contenteditable" && typeof el.selectionStart !== "number" ? "nofield" : "";
  }

  function write(msg) {
    const source = writeSources.get(msg.field);
    const reason = fieldProblem(source);
    if (reason) return reason;
    const undo = msg.type === "undo";
    if (undo ? lastEdit?.field !== msg.field || lastEdit.text !== msg.expect : source.text !== msg.expect) return "changed";
    return source.kind === "contenteditable" ? editContent(source, msg, undo) : editTextField(source, msg, undo);
  }

  // --- highlights ---------------------------------------------------------

  function hlStyle() {
    if (hlSheet || typeof CSSStyleSheet !== "function") return;
    try {
      hlSheet = new CSSStyleSheet();
      document.adoptedStyleSheets = [...document.adoptedStyleSheets, hlSheet];
    } catch {
      hlSheet = null;
      return;
    }
    call(api.storage.local, "get", "ryokuPalette").then((d) => {
      const c = (d && d.ryokuPalette && d.ryokuPalette.colors) || {};
      // without the desktop's palette, the browser's own selection colours
      const bg = /^#[0-9a-f]{6}$/i.test(c.primary_container || "") ? c.primary_container : "Highlight";
      const fg = /^#[0-9a-f]{6}$/i.test(c.on_primary_container || "") ? c.on_primary_container : "HighlightText";
      const rule = `background-color:${bg};color:${fg};`;
      try {
        hlSheet.replaceSync(`::highlight(${HL_NAME}){${rule}}mark[data-ryoku-oni]{${rule}}`);
      } catch {
        // sheet gone with a navigation
      }
    });
  }

  function paint(range) {
    hlStyle();
    if (typeof Highlight === "function" && globalThis.CSS && CSS.highlights) {
      hlRanges.push(range);
      CSS.highlights.set(HL_NAME, new Highlight(...hlRanges));
      return;
    }
    // No Highlight API: wrap each text piece in a mark.
    const { nodes } = textNodes(range.commonAncestorContainer.nodeType === 1 ? range.commonAncestorContainer : range.commonAncestorContainer.parentNode);
    for (const { node } of nodes) {
      if (!range.intersectsNode(node)) continue;
      let n = node;
      const start = node === range.startContainer ? range.startOffset : 0;
      const end = node === range.endContainer ? range.endOffset : n.nodeValue.length;
      if (end <= start) continue;
      if (start > 0) n = n.splitText(start);
      if (end - start < n.nodeValue.length) n.splitText(end - start);
      const mark = document.createElement("mark");
      mark.setAttribute("data-ryoku-oni", "");
      n.parentNode.insertBefore(mark, n);
      mark.appendChild(n);
      hlMarks.push(mark);
    }
  }

  function paintClear(forget) {
    hlRanges = [];
    if (globalThis.CSS && CSS.highlights) CSS.highlights.delete(HL_NAME);
    for (const m of hlMarks) {
      const p = m.parentNode;
      if (!p) continue;
      while (m.firstChild) p.insertBefore(m.firstChild, m);
      p.removeChild(m);
      p.normalize();
    }
    hlMarks = [];
    if (forget) call(api.storage.local, "remove", HL_KEY).catch(() => {});
  }

  function highlight(msg) {
    if (msg.clear) {
      paintClear(true);
      return "";
    }
    if (!sel || !sel.range || sel.field) return "nofield";
    const body = document.body;
    if (!body) return "nofield";
    const { flat } = textNodes(body);
    const start = offsetIn(body, sel.range);
    const anchor = core.quoteAnchor(flat, start, start + sel.range.toString().length);
    paint(sel.range.cloneRange());
    call(api.storage.local, "get", HL_KEY).then((d) => {
      return call(api.storage.local, "set", { [HL_KEY]: core.addAnchor(d && d[HL_KEY], anchor) });
    });
    return "";
  }

  function restoreHighlights() {
    call(api.storage.local, "get", HL_KEY).then((d) => {
      const list = d && d[HL_KEY];
      if (!active || !Array.isArray(list) || !list.length || !document.body) return;
      const { nodes, flat } = textNodes(document.body);
      for (const a of list) {
        const at = core.findQuote(flat, a);
        if (at < 0) continue;
        const r = rangeAt(nodes, at, at + a.exact.length);
        if (r) paint(r);
      }
    });
  }

  // --- readable page text -------------------------------------------------

  const SKIP = new Set([
    "SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "SVG", "CANVAS", "IFRAME", "NAV", "ASIDE", "FOOTER",
    "INPUT", "TEXTAREA", "SELECT", "OPTION", "BUTTON", "FORM", "DIALOG",
  ]);
  const BLOCK = /^(P|DIV|SECTION|ARTICLE|MAIN|HEADER|H[1-6]|LI|UL|OL|TR|TABLE|BLOCKQUOTE|PRE|FIGURE|FIGCAPTION|DD|DT|BR|HR)$/;

  function readableRoot() {
    let best = null;
    let bestLen = 0;
    for (const el of document.querySelectorAll("article, main, [role=main]")) {
      const len = (el.textContent || "").length;
      if (len > bestLen) {
        best = el;
        bestLen = len;
      }
    }
    return best && bestLen > 400 ? best : document.body;
  }

  // readable walks rendered text, skipping chrome, forms and every input
  // value, so no field content ever becomes page text.
  function readable() {
    const root = readableRoot();
    if (!root) return { text: "", truncated: false };
    let out = "";
    let truncated = false;
    const walk = (el) => {
      for (let n = el.firstChild; n; n = n.nextSibling) {
        if (out.length > core.MAX_PAGE) {
          truncated = true;
          return;
        }
        if (n.nodeType === 3) {
          out += n.nodeValue;
          continue;
        }
        if (n.nodeType !== 1 || SKIP.has(n.tagName.toUpperCase()) || n.hidden || n.getAttribute("aria-hidden") === "true") continue;
        if (n.isContentEditable) continue;
        const block = BLOCK.test(n.tagName.toUpperCase());
        if (block) out += "\n";
        walk(n);
        if (block) out += "\n";
      }
    };
    walk(root);
    return { text: core.cleanText(out), truncated };
  }

  // --- messages from the desktop ------------------------------------------

  api.runtime.onMessage.addListener((m, sender, respond) => {
    if (!m || typeof m !== "object") return;
    if (m.type === "ryoku-helper-settings") {
      apply(core.settings(m));
      return;
    }
    if (m.type === "ryoku-image" && active && sender.id === api.runtime.id && m.page === location.href) {
      const image = Array.from(document.images).find(img => (img.currentSrc || img.src) === m.src);
      if (!image || !image.complete || !image.naturalWidth) return;
      core.imagePNG(image).then(respond, err => respond(err.name === "SecurityError" ? "cross-origin" : ""));
      return true;
    }
    if (m.type !== "ryoku-helper" || !active) return;
    const msg = core.fromHost(m.msg);
    if (!msg) return;
    switch (msg.type) {
      case "insert":
      case "replace":
      case "undo": {
        const reason = write(msg);
        if (!reason) {
          reported = false;
          sel = null;
        }
        send({ type: "done", req: msg.req, op: msg.type, ok: !reason, reason });
        break;
      }
      case "highlight": {
        const reason = highlight(msg);
        send({ type: "done", req: msg.req, op: "highlight", ok: !reason, reason });
        break;
      }
      case "collect": {
        if (window !== window.top) break;
        const r = readable();
        send({
          type: "page",
          req: msg.req,
          text: r.text,
          truncated: r.truncated,
          title: document.title,
          url: location.href,
          lang: document.documentElement.lang || "",
        });
        break;
      }
      case "dismiss":
        clearTimeout(timer);
        gesture = 0;
        afterDrag = null;
        reported = false;
        break;
    }
  });

  globalThis.__ryokuHelper = {
    refresh() {
      call(api.storage.local, "get", "ryokuHelper").then((d) => apply(core.settings(d && d.ryokuHelper)), () => {});
    },
  };
  globalThis.__ryokuHelper.refresh();
})();
