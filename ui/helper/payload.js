// What one Send takes with it, in the words the composer, the browser's approval
// step and Ryoni's settings page all use. The list follows what the helper really
// attaches (internal/helper/actions.go): the question, the selection, and for a
// browser selection the site name, with the title and address only when the Page
// chip is on.

// The selection half of the sentence, repeated verbatim by the extension's own
// approval text. A question adds "your question" in front of it.
var selection = "your selected text \u00b7 site name";
var approval = "Sends: " + selection;

// A pill action (Translate, Explain, the numbered rows) sends the selection and
// the site name on the click, so pressing Send is not the only gate. The add-on
// and Ryoni repeat this line word for word.
var carries = "Nothing leaves this computer until you press Send or pick an action.";

// The read-aloud engines that leave this computer. piper and a local voice file
// stay here, so they are not named.
function cloudVoice(id) {
    var engine = String(id || "").split(":")[0].toLowerCase();
    return engine === "elevenlabs" ? "ElevenLabs" : engine === "openai" ? "OpenAI" : "";
}

function sends(state) {
    var context = state.context || [];
    var on = function (key) {
        for (var i = 0; i < context.length; ++i)
            if (context[i].key === key && context[i].on)
                return true;
        return false;
    };
    var parts = ["your question"];
    // pageLines() attaches the Site line to every browser ask, so a right-click
    // on an image sends it with no selected text at all.
    if (state.quote)
        parts.push("your selected text");
    if (state.browser)
        parts.push("site name");
    if (on("page"))
        parts.push("page title and address");
    if (on("image"))
        parts.push("image");
    if (on("copied"))
        parts.push("copied text");
    if (on("screen"))
        parts.push("what is on screen");
    // A read-aloud is one of the actions, and a cloud voice carries the answer to
    // its own service, so the line says so when one is the chosen voice.
    var voice = cloudVoice(state.voice);
    if (voice)
        parts.push("read-aloud text to " + voice);
    return "Sends: " + parts.join(" \u00b7 ");
}

// How long the helper holds what it holds. Threads live in the daemon's memory,
// 32 of them (internal/helper/run.go threadsMax), and expire two idle hours
// after their last use, and only when the next ask runs (expireLocked), so one
// can stay until the helper restarts. A kept excerpt is written to disk
// with its page title and address, newest 500 (internal/helper/store.go), and
// stays there until the person removes it.
var keeps = "Answers stay in memory: the newest 32, each until two hours after its last use, dropped the next time you ask, so an answer can wait there until Oni Helper restarts. Text you keep is saved on this computer with its page title and address, the newest 500, until you remove it.";

if (typeof module !== "undefined")
    module.exports = { sends: sends, keeps: keeps, approval: approval, carries: carries };
