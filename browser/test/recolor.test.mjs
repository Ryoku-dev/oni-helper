import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const source = readFileSync(new URL("../src/content.js", import.meta.url), "utf8");

test("page styling requires Recolor and does not publish palette variables", () => {
  const styles = new Map();
  const colors = { surface: "#101010", on_surface: "#ffffff", primary: "#ff9933", color4: "#123456" };
  let change;
  const document = {
    documentElement: { appendChild: style => styles.set(style.id, style) },
    getElementById: id => styles.get(id),
    createElement: () => ({ remove() { styles.delete(this.id); } }),
  };
  const storage = {
    local: { get: (_, load) => load({ recolorSites: false, ryokuPalette: { colors } }) },
    onChanged: { addListener(fn) { change = fn; } },
  };
  vm.runInNewContext(source, { chrome: { storage }, document, location: { protocol: "https:" } });
  assert.equal(styles.size, 0, "Recolor off injected a style");
  change({ recolorSites: { newValue: true } }, "local");
  const style = styles.get("ryoku-recolor");
  assert.match(style.textContent, /background-color:#101010/);
  assert.doesNotMatch(style.textContent, /--ryoku-|#123456/);
  change({ recolorSites: { newValue: false } }, "local");
  assert.equal(styles.size, 0);
});
