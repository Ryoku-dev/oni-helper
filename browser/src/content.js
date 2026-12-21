// Recolor is opt-in. Keep the rest of the desktop palette in extension storage.
// Runs at document_start so opted-in pages can be colored before they paint.
const api = globalThis.browser || globalThis.chrome;
let current = null; // last palette colors {role: "#rrggbb"}
let recolorOn = false;
let style;

function apply() {
  const legacy = document.getElementById("ryoku-recolor");
  if (legacy?.localName === "style") legacy.remove();

  const { surface, on_surface, primary } = current || {};
  if (!recolorOn || ![surface, on_surface, primary].every(value => typeof value === "string" && /^#[a-f0-9]{6}$/i.test(value))) {
    style?.remove();
    style = null;
    return;
  }
  const root = document.documentElement;
  if (!root) return;
  if (!style) {
    style = document.createElement("style");
    style.id = Array.from(crypto.getRandomValues(new Uint32Array(4))).join("-");
    root.appendChild(style);
  }
  const sheet = style.sheet;
  if (!sheet) return;
  while (sheet.cssRules.length) sheet.deleteRule(0);
  sheet.insertRule(`html,body{background-color:${surface}!important;color:${on_surface}!important;}`, 0);
  sheet.insertRule(`a,a:link,a:visited{color:${primary}!important;}`, 1);
}

function init() {
  const load = data => {
    recolorOn = !!data.recolorSites;
    current = data.ryokuPalette?.colors;
    apply();
  };
  const keys = ["ryokuPalette", "recolorSites"];
  if (globalThis.browser) api.storage.local.get(keys).then(load);
  else api.storage.local.get(keys, load);
  if (!document.documentElement) document.addEventListener("DOMContentLoaded", apply, { once: true });
  if (api.storage.onChanged) {
    api.storage.onChanged.addListener((changes, area) => {
      if (area !== "local" || !(changes.recolorSites || changes.ryokuPalette)) return;
      if (changes.recolorSites) recolorOn = !!changes.recolorSites.newValue;
      if (changes.ryokuPalette) current = changes.ryokuPalette.newValue?.colors;
      apply();
    });
  }
}

// Never recolor the extension's own pages.
if (location.protocol === "https:" || location.protocol === "http:") init();
