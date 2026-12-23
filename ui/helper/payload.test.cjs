const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const Payload = require('./payload.js');
const core = require('../../browser/src/helper-core.js');
const read = file => fs.readFileSync(path.join(__dirname, '../..', file), 'utf8');

test("the sends line names only what the helper attaches", () => {
    assert.equal(Payload.sends({ quote: "", browser: false, context: [] }), "Sends: your question");
    assert.equal(Payload.sends({ quote: "a", browser: false, context: [] }), "Sends: your question · your selected text");
    assert.equal(Payload.sends({ quote: "a", browser: true, context: [] }),
        "Sends: your question · your selected text · site name");
});

test("the chips change the words and a page never implies an address", () => {
    const chips = [{ key: "page", on: true }, { key: "image", on: false }, { key: "copied", on: true }, { key: "screen", on: true }];
    assert.equal(Payload.sends({ quote: "a", browser: true, context: chips }),
        "Sends: your question · your selected text · site name · page title and address · copied text · what is on screen");
});

test("an image-only browser ask names the site it sends", () => {
    // pageLines() adds the Site line for every browser selection, text or not.
    assert.equal(Payload.sends({ quote: "", browser: true, context: [] }), "Sends: your question \u00b7 site name");
    assert.equal(Payload.sends({ quote: "", browser: false, context: [] }), "Sends: your question");
});

test("a cloud voice is named where it sends", () => {
    assert.equal(Payload.sends({ quote: "a", browser: false, context: [], voice: "piper:en-us" }),
        "Sends: your question \u00b7 your selected text");
    assert.equal(Payload.sends({ quote: "a", browser: false, context: [], voice: "local:my-voice" }),
        "Sends: your question \u00b7 your selected text");
    assert.equal(Payload.sends({ quote: "a", browser: false, context: [], voice: "elevenlabs:21m0" }),
        "Sends: your question \u00b7 your selected text \u00b7 read-aloud text to ElevenLabs");
    assert.equal(Payload.sends({ quote: "", browser: true, context: [], voice: "openai:alloy" }),
        "Sends: your question \u00b7 site name \u00b7 read-aloud text to OpenAI");
    // The pill reads the same line the composer builds, with the voice it holds.
    assert.match(read('ui/helper/Composer.qml'), /voice: root\.voice/);
    assert.match(read('ui/helper/HelperHost.qml'), /voice: String\(win\.helper\.speak\.voice/);
});

test("retention says how long each kind is kept", () => {
    assert.match(Payload.keeps, /two hours/);
    assert.match(Payload.keeps, /next time you ask/, "threads are dropped on the next ask, not on a timer");
    assert.match(Payload.keeps, /newest 32/, "run.go keeps 32 threads and drops the oldest");
    assert.match(Payload.keeps, /until Oni Helper restarts/, "an idle thread can stay in memory until the daemon restarts");
    assert.match(Payload.keeps, /newest 500/, "excerpts.json keeps 500 and drops the oldest");
    assert.match(Payload.keeps, /page title and address/);
    assert.match(Payload.keeps, /until you remove it/);
});

test("closing the pill says it hides, not that it disconnects", () => {
    const pill = read('ui/helper/SelectionPill.qml');
    const menu = read('ui/helper/DismissMenu.qml');
    assert.equal(pill.match(/I18n\.tr\("Hide this time"\)/g)?.length, 2, "the × button and its tip should match");
    assert.match(menu, /I18n\.tr\("Hide this time"\)/);
    assert.match(menu, /Oni reads nothing on this site until you turn it back on/);
    assert.match(menu, /Oni reads nothing in this app until you turn it back on/);
    assert.ok(!/Uninstall|Disconnect/.test(menu), "hiding must not read as removing the connection");
});

test("a Send is not the only thing that lets text out", () => {
    assert.equal(Payload.carries, core.CARRIES);
    assert.match(Payload.carries, /press Send or pick an action/);
    assert.match(read('browser/src/popup.js'), /core\.CARRIES/, "the add-on must not promise a Send-only gate");
});

test("every approval surface repeats the same words", () => {
    assert.equal(core.SELECTION_SENDS, Payload.approval);
    assert.match(read('browser/src/popup.js'), /core\.SELECTION_SENDS/);
    for (const engine of ['firefox', 'chromium'])
        assert.ok(JSON.parse(read(`browser/manifest.${engine}.json`)).description.includes(Payload.approval), engine);
});

test("the helper menu row names the thing it opens", () => {
    const host = read('ui/helper/HelperHost.qml');
    assert.match(host, /id: "@settings", name: I18n\.tr\("Oni Helper settings…"\), note: I18n\.tr\("Opens Ryoni"\)/);
    assert.ok(!/Choose model in Ryoni/.test(host), "the chip and the row must not disagree");
});

test("the add-on waits for a selection before saying ready", () => {
    const popup = read('browser/src/popup.js');
    assert.match(popup, /connected \? \(enabled \? "Waiting for a selection" : "Palette only"\)/);
    assert.ok(!/"Connected"/.test(popup), "an open host link is not a selection");
});
