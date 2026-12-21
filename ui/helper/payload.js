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

function sends(state) {
    var context = state.context || [];
    var on = function (key) {
        for (var i = 0; i < context.length; ++i)
            if (context[i].key === key && context[i].on)
                return true;
        return false;
    };
    var parts = ["your question"];
    if (state.quote)
        parts.push(state.browser ? selection : "your selected text");
    if (on("page"))
        parts.push("page title and address");
    if (on("image"))
        parts.push("image");
    if (on("copied"))
        parts.push("copied text");
    if (on("screen"))
        parts.push("what is on screen");
    return "Sends: " + parts.join(" \u00b7 ");
}

// How long the helper holds what it holds. Threads live in the daemon's memory
// and expire two idle hours after their last use (internal/helper/run.go);
// only a kept excerpt or a saved action is written to disk, and it stays there
// until the person removes it.
var keeps = "Answers stay in memory for two hours after their last use. Text you keep is saved on this computer until you remove it.";

if (typeof module !== "undefined")
    module.exports = { sends: sends, keeps: keeps, approval: approval, carries: carries };
