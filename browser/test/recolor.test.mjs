import test from "node:test";
import assert from "node:assert/strict";
import { webcrypto } from "node:crypto";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const source = readFileSync(new URL("../src/content.js", import.meta.url), "utf8");

const colors = { surface: "#101010", on_surface: "#ffffff", primary: "#ff9933", color4: "#123456" };

function loadRecolor(recolorSites, legacy = false) {
  const styles = new Map();
  let change;
  const document = {
    documentElement: { appendChild: style => styles.set(style.id, style) },
    getElementById: id => styles.get(id),
    createElement: localName => ({
      localName,
      textContent: "",
      sheet: {
        cssRules: [],
        insertRule(rule, index = 0) { this.cssRules.splice(index, 0, rule); },
        deleteRule(index) { this.cssRules.splice(index, 1); },
      },
      remove() { styles.delete(this.id); },
    }),
  };
  if (legacy) {
    const style = document.createElement("style");
    style.id = "ryoku-recolor";
    style.textContent = ":root{--ryoku-primary:#ff9933}";
    document.documentElement.appendChild(style);
  }
  const storage = {
    local: { get: (_, load) => load({ recolorSites, ryokuPalette: { colors } }) },
    onChanged: { addListener(fn) { change = fn; } },
  };
  vm.runInNewContext(source, { chrome: { storage }, crypto: webcrypto, document, location: { protocol: "https:" } });
  return { styles, change };
}

test("Recolor off removes the legacy palette style", () => {
  const { styles } = loadRecolor(false, true);
  assert.equal(styles.has("ryoku-recolor"), false, "Recolor off left the legacy palette style");
});

test("Recolor uses a different style id on each page", () => {
  const [first] = loadRecolor(true).styles.keys();
  const [second] = loadRecolor(true).styles.keys();
  assert.notEqual(first, second, "Recolor reused a fixed style id");
  assert.ok(first && second);
});

test("Recolor keeps opt-in palette rules in the sheet and updates them in place", () => {
  const { styles, change } = loadRecolor(false);
  assert.equal(styles.size, 0, "Recolor off injected a style");
  change({ recolorSites: { newValue: true } }, "local");
  const [style] = styles.values();
  assert.equal(style.textContent, "", "Recolor put palette values in style node text");
  assert.deepEqual(style.sheet.cssRules, [
    "html,body{background-color:#101010!important;color:#ffffff!important;}",
    "a,a:link,a:visited{color:#ff9933!important;}",
  ]);

  change({ ryokuPalette: { newValue: { colors: { ...colors, surface: "#202020" } } } }, "local");
  assert.deepEqual([...styles.values()], [style]);
  assert.equal(style.textContent, "");
  assert.equal(style.sheet.cssRules.length, 2);
  assert.match(style.sheet.cssRules[0], /background-color:#202020/);

  change({ recolorSites: { newValue: false } }, "local");
  change({ ryokuPalette: { newValue: { colors } } }, "local");
  assert.equal(styles.size, 0);
});
