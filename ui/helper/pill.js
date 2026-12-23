// The pill's first uses: how many it has had, and a label cut on a whole word.

var LABELLED = 3;

// one more use, never past the count that ends the labels
function used(n) {
    return Math.min(LABELLED, Math.max(0, Math.floor(Number(n) || 0)) + 1);
}

// a use is Ask, a pin, its list or More; hiding the pill is not one
function counts(key) {
    return key !== "close";
}

// the most words of text that fit: fits(candidate) says whether one does.
// A first word that does not fit is cut with an ellipsis, a letter at a time.
function cut(text, fits) {
    var words = String(text).trim().split(/\s+/);
    for (var n = words.length; n > 0; n--) {
        var c = words.slice(0, n).join(" ");
        if (fits(c)) return c;
    }
    var w = words[0] || "";
    while (w.length > 1 && !fits(w + "…")) w = w.slice(0, -1);
    return w.length < (words[0] || "").length ? w + "…" : w;
}

if (typeof module !== "undefined") module.exports = { LABELLED: LABELLED, used: used, counts: counts, cut: cut };
