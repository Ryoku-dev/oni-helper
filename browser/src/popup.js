"use strict";

const api = globalThis.browser || globalThis.chrome;
const core = globalThis.RyokuHelperCore;
const call = (object, name, ...args) => core.call(api, object, name, ...args);
const request = (type, fields) => call(api.runtime, "sendMessage", { type, ...fields });
const save = prefs => call(api.storage.local, "set", prefs);
const $ = id => document.getElementById(id);
const selections = $("selections");
let state;
let host = "";
let refreshId = 0;
let waitingForSite = false;

function notice(message = "") {
  $("notice").textContent = message;
  $("notice").hidden = !message;
}

function paint(palette) {
  if (!palette) return;
  for (const [key, value] of Object.entries(palette.colors || {})) {
    if (/^[a-z][a-z0-9_]*$/.test(key) && /^#[a-f0-9]{6}$/i.test(value)) {
      document.documentElement.style.setProperty("--" + key, value);
    }
  }
  const light = palette.mode === "light";
  document.documentElement.style.colorScheme = light ? "light" : "dark";
  $("mode").textContent = light ? "Light" : "Dark";
  $("palette").hidden = false;
}

function render() {
  const { connected, streaming, desktop, enabled, consent, disabledSites } = state;
  $("connection").textContent = connected ? "Connected" : streaming ? "Palette only" : "Offline";
  $("connection").toggleAttribute("data-online", connected || streaming);
  $("retry").hidden = connected;
  selections.checked = enabled;
  selections.disabled = !desktop;
  const excluded = host && core.siteOff(host, disabledSites);
  if (excluded) waitingForSite = false;
  $("site").hidden = !enabled || !host;
  $("host").textContent = host;
  $("host").title = host;
  $("exclude").textContent = excluded ? "Excluded" : waitingForSite ? "Excluding…" : "Exclude site";
  $("exclude").disabled = !!excluded || waitingForSite;
  $("compose").hidden = !enabled || !!excluded;
  let hint;
  if (!connected) hint = "Connect this browser in Ryoni settings, then reconnect here.";
  else if (!desktop) hint = "Turn on Oni Helper and browser access in Ryoni settings.";
  else if (!enabled) hint = "Allow selected text, images and page addresses to reach Oni Helper on this computer.";
  else if (excluded) hint = "This site is excluded from Oni in all connected browsers.";
  else if (!host) hint = "Selections work on regular web pages. You can still open Oni here.";
  else hint = "Select text or right-click an image to ask Oni.";
  $("hint").textContent = hint;
  selections.title = consent ? "Pause or resume in this browser" : "Allow selection help in this browser";
}

async function refresh(type = "ryoku-helper-state") {
  const id = ++refreshId;
  try {
    const result = await request(type);
    if (id !== refreshId) return;
    state = result;
    render();
  } catch {
    $("connection").textContent = "Offline";
    $("retry").hidden = false;
    selections.disabled = true;
    $("compose").hidden = true;
    notice("Reopen the extension to try again.");
  }
}

async function init() {
  const [prefs, tabs] = await Promise.all([
    call(api.storage.local, "get", ["ryokuPalette", "recolorSites", "followTheme"]),
    call(api.tabs, "query", { active: true, currentWindow: true }),
  ]);
  const tab = tabs[0];
  if (tab && !tab.incognito && core.pageAllowed(tab.url)) host = core.hostOf(tab.url);
  paint(prefs.ryokuPalette);
  $("theme-row").hidden = !api.theme?.update;
  $("follow").checked = prefs.followTheme !== false;
  $("recolor").checked = !!prefs.recolorSites;
  await refresh();
  if (!state?.connected) setTimeout(refresh, 500);
}

for (const [id, key] of [["recolor", "recolorSites"], ["follow", "followTheme"]]) {
  $(id).addEventListener("change", async () => {
    notice();
    try { await save({ [key]: $(id).checked }); }
    catch { $(id).checked = !$(id).checked; notice("Could not save this choice."); }
  });
}

selections.addEventListener("change", async () => {
  notice();
  selections.disabled = true;
  try {
    const enabled = selections.checked;
    if (enabled && !state.consent) {
      const types = ["browsingActivity", "websiteContent"];
      if (!await api.permissions.request({ data_collection: types })) {
        notice("Selection access is off. Your palette still works.");
        return;
      }
    }
    await save({ pauseOni: !enabled });
  } catch {
    notice("Could not change selection access. Check the extension permissions.");
  } finally {
    await refresh();
  }
});

$("retry").addEventListener("click", async () => {
  notice();
  $("retry").disabled = true;
  await refresh("ryoku-reconnect");
  setTimeout(() => { $("retry").disabled = false; refresh(); }, 700);
});

$("exclude").addEventListener("click", async () => {
  if (!host || !state.enabled) return;
  notice();
  waitingForSite = true;
  render();
  await request("ryoku-helper-site-off", { host }).catch(() => {});
  setTimeout(async () => {
    await refresh();
    if (waitingForSite) {
      waitingForSite = false;
      render();
      notice("Oni did not confirm this exclusion. Try again.");
    }
  }, 1500);
});

$("compose").addEventListener("click", async () => {
  const result = await request("ryoku-compose").catch(() => null);
  if (result?.enabled) window.close();
  else notice("Oni is unavailable. Check your desktop connection.");
});

api.storage.onChanged.addListener((changes, area) => {
  if (area !== "local") return;
  if (changes.ryokuPalette) paint(changes.ryokuPalette.newValue);
  if (changes.ryokuHelper || changes.pauseOni) refresh();
});
init().catch(() => notice("Reopen the extension to load your settings."));
