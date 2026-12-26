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

// The plan as one sentence, for a screen reader.
function sentence(plan, tr) {
    if (!plan) return "";
    var parts = [String(plan.title || "")];
    var rows = plan.drawn ? [] : plan.rows || [];
    for (var i = 0; i < rows.length; i++) {
        var r = rows[i];
        parts.push(r.from ? tr("%1, from %2 to %3").arg(r.label).arg(r.from).arg(r.to)
            : r.to ? tr("%1, to %2").arg(r.label).arg(r.to) : String(r.label));
    }
    if (!plan.drawn && more(plan) > 0) parts.push(tr("and %1 more").arg(more(plan)));
    if (plan.note) parts.push(tr("Warning: %1").arg(plan.note));
    return parts.map(function (p) { return p.replace(/[.\s]+$/, ""); }).join(". ") + ".";
}

function where(ask) {
    if (!ask) return "";
    return [ask.where, ask.about].filter(Boolean).join(", ");
}

// What is left of this month's Ember, in whole percent; -1 when not known.
function left(status) {
    var used = status && status.ready !== false ? status.usedPercent : undefined;
    return typeof used === "number" && used >= 0 && used <= 100 ? Math.floor(100 - used) : -1;
}

// A key that must not answer a plan: one pressed before the person could
// read it, or a key still held down from before.
function ignored(armed, autoRepeat, activates) {
    return !armed || (autoRepeat && activates);
}

if (typeof module !== "undefined") module.exports = { stage: stage, more: more, sentence: sentence, where: where, left: left, ignored: ignored };
