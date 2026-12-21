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

test("retention says how long each kind is kept", () => {
    assert.match(Payload.keeps, /two hours/);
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
