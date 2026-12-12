"""Local agent-wiki adapter. Only the JSON document on stdin is model-derived."""
import contextlib
import hashlib
import io
import json
import os
import re
import sys
from pathlib import Path

source, repo, home = map(Path, sys.argv[1:])
sys.path.insert(0, str(source))
from agent_wiki import engine

FILES = {"personal": "topics/memory/preferences.md", "project": "topics/memory/projects.md"}
CLIENTS = {"codex", "claude", "agy", "dsh"}
ATTRIBUTION = "（来自 Persona 本人确认记录）"
# A legacy reason may end with the label just before the review field.
OLD_LABELS = re.compile(r"(?: *" + re.escape(ATTRIBUTION) + r")+(?= 复查时机为|$)")


def revision(section):
    return hashlib.sha256(section.strip().encode()).hexdigest()[:16]


def catalog():
    # Hash exactly the range that the engine's replace_section would replace.
    rows = {}
    for scope, rel in FILES.items():
        path = engine.output_path(repo, rel)
        if not path.exists():
            continue
        if path.stat().st_size > 65536:
            raise ValueError("oversized memory file")
        lines = path.read_text(encoding="utf-8").splitlines()
        for anchor, number in engine.anchors_in("\n".join(lines)):
            if anchor in rows:
                raise ValueError("ambiguous anchor")
            title = lines[number-1].partition("·")[2].strip()
            end = number
            while end < len(lines) and not engine.HEADING_RE.match(lines[end]):
                end += 1
            if not title or len(title) > 100 or engine.check_secrets(title + " " + anchor, rel):
                raise ValueError("unsafe heading")
            rows[anchor] = dict(anchor=anchor, title=title, scope=scope,
                                body="\n".join(lines[number:end]).strip(),
                                revision=revision("\n".join(lines[number-1:end])))
    return rows


def in_scope(row, project):
    if row["scope"] == "personal":
        return not project
    if not project:
        return False
    if row["anchor"].startswith("memory.persona.") or row["body"].startswith("仅用于项目「"):
        return row["body"].startswith("仅用于项目「%s」。" % project)
    return row["title"] == project or row["title"].startswith(project + " · ")


def readable(row):
    # A clipped or structured record cannot be faithfully replaced by one line.
    body = row["body"]
    return (body and len(body.encode()) <= 768 and body.isprintable()
            and not re.search(r"[<>]|[A-Za-z]:[\\/]|https?://|@", body)
            and not engine.check_secrets(body, "memory"))


def candidates(project):
    for row in catalog().values():
        if not in_scope(row, project):
            continue
        if readable(row):
            # Old title-only judgments must not permit a whole-section write.
            row["revision"] = "full-" + row["revision"]
            # The writer adds this label itself. Keep it out of the model's
            # reason field without changing the hash of the original section.
            row["body"] = OLD_LABELS.sub("", row["body"])
        else:
            del row["body"]
            row["revision"] = "withheld"
        yield row


def payload(req):
    # Reject structure injection, including alternate Unicode line breaks.
    title = req["title"].strip()
    body = req["choice"].strip()
    if req["scope"] == "project":
        body = "仅用于项目「%s」。%s" % (req["project"], body)
    for key, label in (("condition", "适用条件"), ("alternative", "备选"),
                       ("reason", "依据"), ("review", "复查时机")):
        if req[key].strip():
            body += " %s为%s" % (label, req[key].strip())
    body = OLD_LABELS.sub("", body) + " " + ATTRIBUTION
    if not title or len(title) > 100 or len(body) > 1600:
        return None
    for text in (title, body):
        if (not text.isprintable() or text.startswith("#") or "<" in text or ">" in text
                or "~~~" in text or chr(96)*3 in text or engine.check_secrets(text, "memory")):
            return None
    return title, body


def save(req):
    content = payload(req)
    if not content:
        return {"state": "blocked"}
    title, body = content
    scope = req["scope"]
    rel = FILES[scope]
    policy = engine.load_policy(repo)
    # Same policy as --policy with skills excluded. Keep validation, entry
    # rendering, fingerprints, rollback and ordinary local commits intact.
    policy["skills"] = {}
    if set(engine.render_targets(policy)) != CLIENTS:
        return {"state": "blocked"}
    disabled = repo / ".local/disabled-clients.json"
    if disabled.exists() and CLIENTS.intersection(json.loads(disabled.read_text(encoding="utf-8"))):
        return {"state": "blocked"}
    if engine.run_git(repo, ["status", "--porcelain"], check=True).stdout:
        return {"state": "edited"}

    rows = catalog()
    new = req["anchor"] == "new"
    generated = "memory.persona." + req["key"]
    anchor = generated if new else req["anchor"]
    old = rows.get(anchor)
    wanted = revision("### %s · %s\n%s" % (anchor, title, body))
    conflict = {"state": "conflict"}
    if req["previous"] and req["previous"] != anchor:
        return conflict
    if old:
        if old["scope"] != scope or not in_scope(old, req["project"]):
            return conflict
        if anchor.startswith("memory.persona.") and anchor != generated:
            return conflict
        # Identical content is also how a retry resumes after commit but before render.
        if old["revision"] != wanted:
            if new or not readable(old) or req["revision"] != "full-" + old["revision"]:
                return conflict
            if req["expected"] and req["expected"] != old["revision"]:
                return conflict
    elif not new or req["previous"] or req["revision"]:
        return conflict
    elif any(r["scope"] == scope and r["title"] == title for r in rows.values()):
        return conflict

    with contextlib.redirect_stdout(io.StringIO()):
        engine.upsert(repo, policy, rel, anchor, title, body, home=home)
    commit = engine.head_short_sha(repo)
    state = engine.load_state(repo, home)
    if (not re.fullmatch("[0-9a-f]{4,64}", commit) or state.get("source_sha") != commit
            or set(state.get("clients", {})) != CLIENTS or catalog()[anchor]["revision"] != wanted):
        return {"state": "retry"}
    return dict(state="synced", anchor=anchor, revision=wanted, commit=commit)


def main(req):
    if "catalog" in req:
        return list(candidates(req["catalog"]))
    # Compare the model's snapshot and upsert under the same engine lock.
    # The child process owns this lock for its entire write, including render.
    os.environ.pop("AGENT_WIKI_LOCK_HELD", None)
    with engine.mutation_lock(repo):
        os.environ["AGENT_WIKI_LOCK_HELD"] = "1"
        try:
            return save(req)
        except SystemExit as exc:
            message = str(exc)
            if "外部改动" in message or "目标发生变化" in message or "未提交改动" in message:
                return {"state": "edited"}
            if "写入被拒绝" in message or "退役" in message:
                return {"state": "blocked"}
            return {"state": "retry"}


print(json.dumps(main(json.load(sys.stdin)), ensure_ascii=False))
