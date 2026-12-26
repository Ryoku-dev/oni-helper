const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

// Every corner and colour of Oni's surfaces comes from the style files
// (docs/lithic/styles.md): a shape names a part, a colour a paint or role.
// A number, a style's name or a colour value in a surface breaks the others.
const files = ['.', 'look'].flatMap(d => fs.readdirSync(path.join(__dirname, d))
    .filter(f => f.endsWith('.qml')).map(f => path.join(d, f)));
const lines = f => fs.readFileSync(path.join(__dirname, f), 'utf8').split('\n')
    .map((text, i) => ({ text, at: `${f}:${i + 1}` }));
const style = /\b[Ll]ook\.(lithic|material|adwaita|fluent)\b/;

// the corner table's parts, as "What an app names" lists them
const parts = new Set(['button', 'buttonPress', 'iconButton', 'iconButtonPress', 'fab', 'fabPress',
    'splitInner', 'splitInnerPress', 'key', 'field', 'fieldPress', 'search', 'chip', 'chipOn',
    'chipPress', 'segmentTrack', 'segment', 'segmentOn', 'segmentPress', 'switchTrack', 'switchKnob',
    'slider', 'tab', 'tabMark', 'swatch', 'row', 'rowInner', 'rowHover', 'card', 'tile', 'pane',
    'nav', 'railItem', 'menu', 'menuItem', 'menuItemEdge', 'dialog', 'drawer', 'snackbar',
    'tooltip', 'toolbar', 'badge', 'progress', 'thumb']);

test('a corner is a part of the style, never a number or a style name', () => {
    for (const f of files) {
        for (const { text, at } of lines(f)) {
            const m = text.match(/\b(radius|cut|cutSize|cut(?:Top|Bottom)(?:Left|Right)|part|shapePart|partTo|fromPart|toPart)\s*:\s*(.+)$/);
            if (!m || text.includes('property var')) continue;
            const value = m[2].trim();
            assert.ok(!style.test(value), `${at} picks a corner by style`);
            assert.ok(!/^\d+(\.\d+)?$/.test(value) || Number(value) === 0, `${at} writes a corner by hand`);
            assert.ok(!/(width|height) \/ 2/.test(value), `${at} makes a pill from a size`);
            for (const [, name] of value.matchAll(/(?<![=!]==\s*)"([a-zA-Z]+)"/g))
                assert.ok(parts.has(name), `${at} names no part: ${name}`);
        }
    }
});

// the pills float over the page like Material's floating toolbar, a pill there
test('a floating pill takes the toolbar corner', () => {
    for (const f of ['SelectionPill.qml', 'ReadAloudPill.qml'])
        assert.ok(lines(f).some(({ text }) => /shapePart:\s*Look\.toolbar\b/.test(text)), `${f} keeps the menu corner`);
});

test('Look keeps no corner of its own', () => {
    for (const { text, at } of lines('look/Look.qml'))
        assert.ok(!/property real cut\w*:/.test(text), `${at} holds a corner`);
});

test('a colour is a role, never a value or a style name', () => {
    for (const f of files) {
        for (const { text, at } of lines(f)) {
            assert.ok(!/"#[0-9a-fA-F]{3,8}"/.test(text), `${at} writes a colour by hand`);
            if (/\b(fill|color|strokeColor|stroke|ink|property color \w+)\s*:/.test(text))
                assert.ok(!style.test(text), `${at} picks a colour by style`);
        }
    }
});

// the first three uses name each button; after that the pill is glyphs only
test('the pill names its buttons for three uses, then shows icons only', () => {
    const pill = fs.readFileSync(path.join(__dirname, 'SelectionPill.qml'), 'utf8');
    assert.match(pill, /readonly property bool labelled: root\.seen < PillUse\.LABELLED/);
    // read once when the pill appears, so the third click never shrinks it under its menu
    assert.match(pill, /Component\.onCompleted:[\s\S]*?root\.seen = root\.uses;/);
    assert.match(pill, /onVisibleChanged: if \(visible\) root\.seen = root\.uses\n/);
    assert.ok(!/function counted[\s\S]*?\n    }/.exec(pill)[0].includes('seen'), 'a click moves seen');
    assert.match(pill, /pill\.json/);
    assert.equal(require('./pill.js').LABELLED, 3);
    assert.ok(/function counted\(key\)[\s\S]*?PillUse\.used\(/.test(pill), "a click is counted");
    // Ask, a pin, its list and More count; Hide this time does not
    assert.equal((pill.match(/root\.counted\(/g) || []).length, 5);
    assert.match(pill, /label: I18n\.tr\("Hide this time"\)[\s\S]*?onClicked: root\.close\(\)\n/);
    assert.match(pill, /already says its name/);
});

// the pill takes no keys of its own, so Ask Oni's tooltip tells where the keyboard way in is
test("Ask Oni's tooltip shows the selection shortcut, the one the installer binds", () => {
    const pill = fs.readFileSync(path.join(__dirname, 'SelectionPill.qml'), 'utf8');
    const bound = fs.readFileSync(path.join(__dirname, '../../packaging/shortcuts.py'), 'utf8');
    assert.match(pill, /property var shortcut: \["Super", "Shift", "O"\]/);
    assert.match(pill, /root\.tipShown === "mark" \? root\.shortcut/);
    assert.match(bound, /"SUPER \+ SHIFT \+ O", COMMAND \+ " open"/);
});

// the answer window has one solid action, Copy or Replace, and names its header buttons
test('the deck has exactly one solid chip and the header buttons have tooltips', () => {
    const src = fs.readFileSync(path.join(__dirname, 'AnswerWindow.qml'), 'utf8');
    const deck = src.slice(src.indexOf('id: deck'));
    const tiers = [...deck.matchAll(/tier:\s*([^\n]+)/g)].map(m => m[1]);
    assert.equal(tiers.filter(t => /"accent"/.test(t)).length, 1, 'one accent chip: ' + tiers.join(' | '));
    assert.ok(!tiers.some(t => /"tonal"/.test(t)), 'no grey chip beside it');
    assert.match(deck, /text: I18n\.tr\("Insert below"\)\s+tier: "quiet"/);
    for (const key of ['pin', 'close'])
        assert.ok(src.includes(`root.headHover("${key}", hovered)`), `${key} has no tooltip`);
    assert.match(src, /function modelRect\(\)[\s\S]*?modelButton\.mapToItem\(root/);
});

// lists say what is true when they are empty, and a notes line is never cut off
test('an empty list says why by its kind, a single hit has no headers, notes wrap', () => {
    const list = fs.readFileSync(path.join(__dirname, 'SubList.qml'), 'utf8');
    assert.match(list, /emptyText: root\.kind === "language" \? I18n\.tr\("No language matches"\) : I18n\.tr\("No voice installed"\)/);
    assert.match(list, /text: root\.emptyText/);
    assert.ok(!/text: I18n\.tr\("No language matches"\)\n/.test(list.replace(/emptyText[^\n]*\n/, '')), 'the empty row still says languages for every kind');
    assert.equal((list.match(/!root\.single &&/g) || []).length, 3, 'Recent, the rule and All languages go with one hit');
    const dismiss = fs.readFileSync(path.join(__dirname, 'DismissMenu.qml'), 'utf8');
    assert.match(dismiss, /text: r\.modelData\.note;[^\n]*wrapMode: Text\.WordWrap/);
    assert.match(dismiss, /height: Math\.max\(Math\.round\(50 \* root\.s\), words\.implicitHeight/);
});

// the model menu opens under the header's real Model button, never a guessed offset
test("the answer's model menu is anchored on AnswerWindow.modelRect()", () => {
    const host = fs.readFileSync(path.join(__dirname, 'HelperHost.qml'), 'utf8');
    assert.match(host, /win\.menu === "model" && stageLoader\.item && stageLoader\.item\.modelRect\)/);
    assert.doesNotMatch(host, /winW - Math\.round\(104/);
});

// Translate keeps a language chip in the answer header that asks the same
// text again in another language, as a new page; the title names the language
test('a translation names its language and changes it from the answer header', () => {
    const win = fs.readFileSync(path.join(__dirname, 'AnswerWindow.qml'), 'utf8');
    const host = fs.readFileSync(path.join(__dirname, 'HelperHost.qml'), 'utf8');
    const head = win.slice(win.indexOf('id: headTitle'), win.indexOf('id: modelButton'));
    assert.match(head, /id: langChip[\s\S]*?visible: root\.language !== ""[\s\S]*?text: root\.language[\s\S]*?onClicked: root\.languageMenu\(\)/);
    // the chip stands for the title's last word, so the language is never cut off
    assert.match(head, /text: headTitle\.chipped \? headTitle\.full\.slice\(0, -root\.language\.length\)\.trim\(\) : headTitle\.full/);
    assert.match(head, /Accessible\.name: headTitle\.full/);
    assert.match(win, /readonly property string language: root\.turns\.length === 1 && root\.lastTurn\.action === "translate"/);
    assert.match(win, /function langRect\(\)[\s\S]*?langChip\.mapToItem\(root/);
    assert.match(host, /onLanguageMenu: win\.openMenu\("lang", "window"\)/);
    assert.match(host, /win\.menuOwner === "window" && win\.menu === "lang" && stageLoader\.item && stageLoader\.item\.langRect/);
    // in the window it is a new page of the same answer, never a new thread on screen
    assert.match(host, /function pickLanguage\(name\)[\s\S]*?owner === "window"[\s\S]*?win\.helper\.call\("regenerate", \{ language: name, title: win\.translateTitle\(name\) \}/);
    assert.match(host, /function translateTitle\(name\) \{ return I18n\.tr\("Translate to %1"\)\.arg\(name\); \}/);
    assert.match(host, /if \(id === "translate" && !\(extra && extra\.title\)\) args\.title = win\.translateTitle\(args\.language\)/);
});

// the answer's Model button says which model answers, a quiet chip with the
// composer's caret; the model named under an answer opens the same menu
test("the answer header's Model button is a labelled chip and the byline opens it too", () => {
    const win = fs.readFileSync(path.join(__dirname, 'AnswerWindow.qml'), 'utf8');
    assert.match(win, /ModelChip \{\s+id: modelButton[\s\S]*?name: root\.modelName[\s\S]*?open: root\.modelOpen[\s\S]*?onClicked: root\.settings\(\)/);
    assert.doesNotMatch(win, /IconButton \{\s+id: modelButton/);
    assert.match(win, /onModel: root\.settings\(\)/);
    const turn = fs.readFileSync(path.join(__dirname, 'Turn.qml'), 'utf8');
    assert.match(turn, /signal model\(\)/);
    assert.match(turn, /id: bylineArea[\s\S]*?enabled: root\.last && !root\.writing && byline\.modelName !== ""[\s\S]*?onClicked: root\.model\(\)/);
    const host = fs.readFileSync(path.join(__dirname, 'HelperHost.qml'), 'utf8');
    assert.match(host, /modelName: win\.modelName\s+modelOni: !!win\.helper\.modelNow\.oni[\s\S]*?modelOpen: win\.menu === "model" && win\.menuOwner === "window"/);
});

// accent belongs to the one main button: an open model chip stays a quiet
// chip, shown open by its state layer, never the accent-filled chipOn paint
test('the model chip stays quiet while its menu is open', () => {
    const chip = fs.readFileSync(path.join(__dirname, 'ModelChip.qml'), 'utf8');
    assert.doesNotMatch(chip, /chipOn/);
    assert.match(chip, /part: "chip"/);
    assert.match(chip, /fill: Lithic\.stateFill\(Lithic\.paint\("chip"\), root\.ink, root\.hovered \|\| root\.open, false\)/);
});

// a failed answer says what happened; its card holds Retry, the one solid
// action, and Choose another model, which opens the popup's model menu and
// asks again on the pick
test('the error card offers Retry and another model, never Ryoni settings', () => {
    const turn = fs.readFileSync(path.join(__dirname, 'Turn.qml'), 'utf8');
    const card = turn.slice(turn.indexOf('// what went wrong'), turn.indexOf('// who wrote it'));
    assert.match(card, /text: I18n\.tr\("Retry"\)[\s\S]*?tier: "accent"[\s\S]*?onClicked: root\.regenerate\(\)/);
    assert.match(card, /text: I18n\.tr\("Choose another model"\)[\s\S]*?tier: "quiet"[\s\S]*?onClicked: root\.model\(\)/);
    assert.match(turn, /id: splitAction[\s\S]*?visible: root\.last && !root\.failed/);
    const win = fs.readFileSync(path.join(__dirname, 'AnswerWindow.qml'), 'utf8');
    assert.match(win, /if \(root\.failed\) out\.push\("regen", "choose"\);/);
    assert.match(win, /case "choose": root\.settings\(\); break;/);
    const host = fs.readFileSync(path.join(__dirname, 'HelperHost.qml'), 'utf8');
    assert.match(host, /const retry = win\.view === "window" && win\.phase === "error";[\s\S]*?else if \(retry\) \{[\s\S]*?win\.helper\.call\("regenerate", \{\}, win\.settleCall\)/);
});

// From the keyboard a failed answer's ring lands on Retry, and Copy with
// nothing to copy does nothing: Enter used to copy an empty answer and close.
test('the keyboard reaches Retry on a failed answer, never an empty Copy', () => {
    const win = fs.readFileSync(path.join(__dirname, 'AnswerWindow.qml'), 'utf8');
    assert.match(win, /onWritingChanged: [^\n]*root\.cursor = root\.writing \|\| root\.failed \? "regen" : "primary"/);
    assert.match(win, /function primaryAction\(\) \{\s*if \(root\.copiedNote \|\| !root\.hasAnswer\) return;/);
});

// the host places the note by the surface that made the choice
test('the note opens by the open surface, not at the bottom of the screen', () => {
    const host = fs.readFileSync(path.join(__dirname, 'HelperHost.qml'), 'utf8');
    assert.match(host, /function note\(text, undo, putBack\) \{[\s\S]*?win\.noteAt = win\.view !== "" && win\.view !== "shrunk" \? Placement\.note\(win\.stageBox/);
    assert.match(host, /id: placard[\s\S]*?x: win\.noteAt \? win\.noteAt\.x[\s\S]*?y: win\.noteAt \? win\.noteAt\.y/);
});

// Measured on niri (no pointer IPC): mouse-up to pill was ~170 ms in the
// browser, then ~70 ms of pointer probe and ~80 ms to build and size the
// overlay, one after the other. The overlay is now built while the probe looks.
test('the overlay is built while the pointer probe looks, not after it', () => {
    const oni = fs.readFileSync(path.join(__dirname, '..', 'OniHelper.qml'), 'utf8');
    const probing = oni.slice(oni.indexOf('f.anchor.kind === "probe"'), oni.indexOf('if (oni.probing) {'));
    assert.match(probing, /oni\.deferredFrame = f;[\s\S]*?probe\.start\(\);[\s\S]*?oni\.up = true;[\s\S]*?return;/);
    // the overlay built early shows nothing until the deferred frame lands
    const host = fs.readFileSync(path.join(__dirname, 'HelperHost.qml'), 'utf8');
    assert.match(host, /win\.seenSeq = win\.helper\.doneSeq;/);
});
