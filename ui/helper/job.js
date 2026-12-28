// What the job window shows of a page that asked an app.

// looking | plan | working | done | failed | undone | answer | error | stopped
function stage(page, pending) {
    if (pending || !page) return "looking";
    var plan = page.plan;
    if (plan) {
        if (plan.state === "waiting") return "plan";
        if (plan.state === "working" || plan.state === "undoing") return "working";
        return plan.state === "failed" || plan.state === "undone" ? plan.state : "done";
    }
    if (page.state === "error") return "error";
    if (page.state === "cancelled") return "stopped";
    return page.state === "done" ? "answer" : "looking";
}

// How many changes a plan makes beyond the rows it names.
function more(plan) {
    return Math.max(0, Number(plan && plan.total || 0) - (plan && plan.rows || []).length);
}

// The app's own words for a plan. A fixed question has a translation; a title
// with a count in it has none, and then its button stays in the same language.
function words(plan, tr) {
    var title = String(plan && plan.title || ""), yes = String(plan && plan.yes || ""), note = String(plan && plan.note || "");
    if (tr(title) === title) return { title: title, yes: yes, note: note };
    return { title: tr(title), yes: tr(yes), note: tr(note) };
}

// The plan as one sentence, for a screen reader.
function sentence(plan, tr) {
    if (!plan) return "";
    var own = words(plan, tr);
    var parts = [own.title];
    var rows = plan.drawn ? [] : plan.rows || [];
    for (var i = 0; i < rows.length; i++) {
        var r = rows[i];
        parts.push(r.from ? tr("%1, from %2 to %3").arg(r.label).arg(r.from).arg(r.to)
            : r.to ? tr("%1, to %2").arg(r.label).arg(r.to) : String(r.label));
    }
    if (!plan.drawn && more(plan) > 0) parts.push(tr("and %1 more").arg(more(plan)));
    if (own.note) parts.push(plan.warn ? tr("Warning: %1").arg(own.note) : own.note);
    return parts.map(function (p) { return p.replace(/[.\s]+$/, ""); }).join(". ") + ".";
}

function where(ask) {
    if (!ask) return "";
    return [ask.where, ask.about].filter(Boolean).join(", ");
}

// What is left of Ember: { percent } of this month with the plan, 0 only when nothing is, { asks, of }
// free asks without it, null when not known. An answer still being written
// keeps its count after the last one is taken.
function left(status, writing) {
    if (!status || status.ready === false && !(writing && status.asks)) return null;
    if (status.asks) return { asks: status.asks.left, of: status.asks.limit };
    var used = status.usedPercent;
    return typeof used === "number" && used >= 0 && used <= 100 ? { percent: used < 100 ? Math.max(1, Math.floor(100 - used)) : 0 } : null;
}

if (typeof module !== "undefined") module.exports = { stage: stage, more: more, words: words, sentence: sentence, where: where, left: left };
