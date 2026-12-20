// Ryoku Theme content script: exposes palette CSS vars and an optional recolor.
// Runs at document_start on all pages.
const api = globalThis.browser || globalThis.chrome;
const STYLE_ID = "ryoku-recolor";

let current = null; // last palette colors {role: "#rrggbb"}
let recolorOn = false;

function kebab(s) {
  return s.replace(/_/g, "-");
}

// :root vars for every role the host sent, plus the guarded global recolor.
function buildCss(colors, recolor) {
  let vars = "";
  for (const [key, value] of Object.entries(colors)) {
    if (/^[a-z][a-z0-9_]*$/.test(key) && /^#[a-f0-9]{6}$/i.test(value)) {
      vars += "--ryoku-" + kebab(key) + ":" + value + ";";
    }
  }
  let css = ":root{" + vars + "}";
  if (recolor) {
    css += "html,body{background-color:var(--ryoku-surface)!important;color:var(--ryoku-on-surface)!important;}";
    css += "a,a:link,a:visited{color:var(--ryoku-primary)!important;}";
  }
  return css;
}

function apply() {
  if (!current) return;
  const root = document.documentElement;
  if (!root) return;
  let style = document.getElementById(STYLE_ID);
  if (!style) {
    style = document.createElement("style");
    style.id = STYLE_ID;
    root.appendChild(style); // valid before <head> exists at document_start
  }
  style.textContent = buildCss(current, recolorOn);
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
      if (changes.ryokuPalette && changes.ryokuPalette.newValue) current = changes.ryokuPalette.newValue.colors;
      apply();
    });
  }
}

// Never recolor the extension's own pages.
if (location.protocol === "https:" || location.protocol === "http:") init();
