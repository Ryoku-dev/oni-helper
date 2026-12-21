const test = require('node:test');
const assert = require('node:assert/strict');
const Payload = require('./payload.js');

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
