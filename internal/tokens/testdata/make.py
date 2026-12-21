import json
import os
import shutil
import sqlite3
import struct
import sys

out = sys.argv[1]
os.makedirs(out, exist_ok=True)


def fresh(path):
    for f in (path, path + "-wal", path + "-shm"):
        if os.path.exists(f):
            os.remove(f)
    return sqlite3.connect(path)


def varint(n):
    b = bytearray()
    while True:
        c = n & 0x7F
        n >>= 7
        if n:
            b.append(c | 0x80)
        else:
            b.append(c)
            return bytes(b)


def field(num, wire, payload):
    return varint(num << 3 | wire) + payload


def num(n, v):
    return field(n, 0, varint(v))


def msg(n, b):
    return field(n, 2, varint(len(b)) + b)


def f32(n, v):
    return field(n, 5, struct.pack("<f", v))


oc = fresh(os.path.join(out, "opencode.db"))
oc.execute("""CREATE TABLE `project` (`id` text PRIMARY KEY, `worktree` text NOT NULL, `time_created` integer NOT NULL)""")
oc.execute("""CREATE TABLE `session_v2` (
          `id` text PRIMARY KEY,
          `project_id` text NOT NULL,
          `workspace_id` text,
          `parent_id` text,
          `fork_session_id` text,
          `fork_boundary` text,
          `slug` text NOT NULL,
          `directory` text NOT NULL,
          `path` text,
          `title` text,
          `version` text NOT NULL,
          `share_url` text,
          `summary_additions` integer,
          `summary_deletions` integer,
          `summary_files` integer,
          `summary_diffs` text,
          `metadata` text,
          `cost` real DEFAULT 0 NOT NULL,
          `tokens_input` integer DEFAULT 0 NOT NULL,
          `tokens_output` integer DEFAULT 0 NOT NULL,
          `tokens_reasoning` integer DEFAULT 0 NOT NULL,
          `tokens_cache_read` integer DEFAULT 0 NOT NULL,
          `tokens_cache_write` integer DEFAULT 0 NOT NULL,
          `revert` text,
          `permission` text,
          `agent` text,
          `model` text,
          `time_created` integer NOT NULL,
          `time_updated` integer NOT NULL,
          `time_busy` integer,
          `time_idle` integer,
          `time_viewed` integer,
          `idle_outcome` text,
          `time_compacting` integer,
          `time_archived` integer,
          `time_suspended` integer,
          `resume_attempts` integer DEFAULT 0 NOT NULL,
          CONSTRAINT `fk_session_v2_project_id_project_id_fk` FOREIGN KEY (`project_id`) REFERENCES `project`(`id`) ON DELETE CASCADE
        )""")
oc.execute("""CREATE TABLE `session_message` (
          `id` text PRIMARY KEY,
          `session_id` text NOT NULL,
          `type` text NOT NULL,
          `seq` integer NOT NULL,
          `time_created` integer NOT NULL,
          `time_updated` integer NOT NULL,
          `data` text NOT NULL,
          CONSTRAINT `fk_session_message_session_id_session_v2_id_fk` FOREIGN KEY (`session_id`) REFERENCES `session_v2`(`id`) ON DELETE CASCADE
        )""")
oc.execute("CREATE UNIQUE INDEX `session_message_session_seq_idx` ON `session_message` (`session_id`,`seq`)")
oc.execute("INSERT INTO project VALUES ('p1', '/work', 1)")

base = 1800000000000
sessions = [
    ("ses_old", None, "/work/a", base - 60000, base - 50000, None, (500, 20, 0, 100, 0), 0.0, "opencode/old-model"),
    ("ses_mine", None, "/work/a", base + 5000, base + 90000, None, (9100, 410, 60, 12000, 30), 0.0123, "opencode/big-pickle"),
    ("ses_child", "ses_mine", "/work/a", base + 20000, base + 99000, None, (700, 70, 0, 0, 0), 0.0, "opencode/big-pickle"),
    ("ses_empty", None, "/work/a", base + 40000, base + 99500, None, (0, 0, 0, 0, 0), 0.0, "llamacpp/local"),
    ("ses_gone", None, "/work/a", base + 41000, base + 99800, base + 99900, (300, 30, 0, 0, 0), 0.0, "opencode/big-pickle"),
    ("ses_other", None, "/work/b", base + 6000, base + 99999, None, (800, 80, 0, 0, 0), 0.0, "opencode/big-pickle"),
]
for sid, parent, d, created, updated, archived, t, cost, model in sessions:
    provider, mid = model.split("/")
    oc.execute(
        "INSERT INTO session_v2 (id, project_id, parent_id, slug, directory, title, version, summary_diffs, cost, tokens_input, tokens_output, tokens_reasoning, tokens_cache_read, tokens_cache_write, agent, model, time_created, time_updated, time_archived) VALUES (?, 'p1', ?, 'slug', ?, 'a title', '2.4.6', ?, ?, ?, ?, ?, ?, ?, 'build', ?, ?, ?, ?)",
        (sid, parent, d, "x" * 3000, cost, t[0], t[1], t[2], t[3], t[4], json.dumps({"id": mid, "providerID": provider}), created, updated, archived),
    )

def assistant(tokens, created, completed, model):
    provider, mid = model.split("/")
    d = {"time": {"created": created}, "agent": "build", "model": {"id": mid, "providerID": provider, "variant": "default"}, "content": [{"type": "text", "text": "y" * 2500}], "finish": "stop", "cost": 0}
    if completed:
        d["time"]["completed"] = completed
    if tokens is not None:
        d["tokens"] = {"input": tokens[0], "output": tokens[1], "reasoning": tokens[2], "cache": {"read": tokens[3], "write": tokens[4]}}
    return json.dumps(d)

rows = [
    ("m1", "ses_old", "user", 1, base - 59000, json.dumps({"time": {"created": base - 59000}, "text": "a question"})),
    ("m2", "ses_old", "assistant", 2, base - 58000, assistant((500, 20, 0, 100, 0), base - 58000, base - 57000, "opencode/old-model")),
    ("m3", "ses_mine", "user", 1, base + 6000, json.dumps({"time": {"created": base + 6000}, "text": "first"})),
    ("m4", "ses_mine", "assistant", 2, base + 7000, assistant((8000, 200, 40, 1000, 0), base + 7000, base + 9000, "opencode/big-pickle")),
    ("m5", "ses_mine", "user", 3, base + 30000, json.dumps({"time": {"created": base + 30000}, "text": "second"})),
    ("m6", "ses_mine", "assistant", 4, base + 31000, assistant((1100, 210, 20, 11000, 30), base + 31000, base + 60000, "opencode/big-pickle")),
    ("m7", "ses_other", "assistant", 1, base + 61000, assistant((800, 80, 0, 0, 0), base + 61000, base + 62000, "opencode/big-pickle")),
    ("m8", "ses_mine", "user", 5, base + 80000, json.dumps({"time": {"created": base + 80000}, "text": "third"})),
    ("m9", "ses_mine", "assistant", 6, base + 81000, assistant(None, base + 81000, None, "opencode/big-pickle")),
    ("m10", "ses_child", "assistant", 1, base + 98000, assistant((700, 70, 0, 0, 0), base + 98000, base + 98500, "opencode/big-pickle")),
]
for r in rows:
    oc.execute("INSERT INTO session_message VALUES (?, ?, ?, ?, ?, ?, ?)", (r[0], r[1], r[2], r[3], r[4], r[4], r[5]))
oc.commit()
oc.close()

agy = fresh(os.path.join(out, "antigravity.db"))
agy.execute("CREATE TABLE `trajectory_meta` (`trajectory_id` text,`cascade_id` text,`trajectory_type` integer,`source` integer,PRIMARY KEY (`trajectory_id`))")
agy.execute("CREATE TABLE `steps` (`idx` integer,`step_type` integer NOT NULL DEFAULT 0,`status` integer NOT NULL DEFAULT 0,`has_subtrajectory` numeric NOT NULL DEFAULT false,`metadata` blob,`error_details` blob,`permissions` blob,`task_details` blob,`render_info` blob,`step_payload` blob,`step_format` integer NOT NULL DEFAULT 0,PRIMARY KEY (`idx`))")
agy.execute("CREATE INDEX `idx_steps_status` ON `steps`(`status`)")
agy.execute("CREATE TABLE `gen_metadata` (`idx` integer,`data` blob,`size` integer NOT NULL DEFAULT 0,PRIMARY KEY (`idx`))")
agy.execute("CREATE TABLE `trajectory_metadata_blob` (`id` text DEFAULT \"main\",`data` blob,PRIMARY KEY (`id`))")

def stamp(n, sec, nano):
    return msg(n, num(1, sec) + num(2, nano))

def usage(i, o, cw, cr, think):
    return num(1, 1525) + num(2, i) + num(3, o) + num(4, cw) + num(5, cr) + num(6, 24) + msg(7, b"message-1") + num(9, think) + num(10, o - think)

steps = [
    (0, 14, stamp(1, 1800000000, 0) + num(3, 4)),
    (1, 15, stamp(1, 1800000001, 0) + stamp(8, 1800000004, 500000000) + msg(9, usage(11000, 140, 0, 0, 80)) + f32(10, 0.25) + num(11, 1525)),
    (2, 14, stamp(1, 1800000100, 0) + num(3, 4)),
    (3, 15, stamp(1, 1800000101, 0) + stamp(8, 1800000109, 0) + msg(9, usage(3000, 260, 100, 12000, 60)) + f32(10, 0.5) + num(11, 1525)),
    (4, 8, stamp(1, 1800000110, 0)),
]
for idx, typ, meta in steps:
    agy.execute("INSERT INTO steps (idx, step_type, status, metadata, step_payload) VALUES (?, ?, 3, ?, ?)", (idx, typ, meta, b"z" * 1500))

def gen(used, limit, name):
    filler = msg(2, msg(3, b"w" * 6000))
    body = msg(2, num(2, 1) + msg(3, b"q" * 3000)) + num(3, 1525) + msg(9, num(2, 18446744073709551615) + msg(10, num(1, used) + msg(3, b"groups") + num(4, limit))) + msg(19, b"gemini-test") + msg(21, name)
    return filler + msg(3, num(1, 1525) + num(6, 262144)) + msg(4, b"trajectory-1") + msg(1, body)

agy.execute("INSERT INTO gen_metadata VALUES (0, ?, 0)", (gen(15000, 512000, b"Test Model (Low)"),))
agy.execute("INSERT INTO gen_metadata VALUES (1, ?, 0)", (gen(64000, 512000, b"Test Model (High)"),))
agy.commit()
agy.close()
