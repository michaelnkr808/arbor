import base64
import gzip
import json
import os
import sys

import sqlite3

out = sys.argv[1]
os.makedirs(out, exist_ok=True)


def fresh(path):
    for f in (path, path + "-wal", path + "-shm"):
        if os.path.exists(f):
            os.remove(f)
    return sqlite3.connect(path)


CATALOG = [
    {"info": {"id": "opencode", "settings": {"baseURL": "https://opencode.ai/inference/openai/v1"}}, "models": [
        {"id": "zen-free", "cost": [{"input": 0, "output": 0, "cache": {"read": 0, "write": 0}}]},
        {"id": "zen-paid", "cost": [{"input": 1, "output": 5, "cache": {"read": 0.1, "write": 0}}]},
        {"id": "dated", "cost": [{"input": 0, "output": 0, "cache": {"read": 0, "write": 0}}]},
    ]},
    {"info": {"id": "lmstudio", "settings": {"baseURL": "http://127.0.0.1:1234/v1"}}, "models": [
        {"id": "qwen", "cost": [{"input": 0, "output": 0, "cache": {"read": 0, "write": 0}}]},
    ]},
    {"info": {"id": "anthropic", "settings": {"baseURL": "https://api.anthropic.com/v1"}}, "models": [
        {"id": "sonnet", "cost": [{"input": 3, "output": 15, "cache": {"read": 0.3, "write": 3.75}}]},
    ]},
]


def catalog(oc):
    oc.execute("CREATE TABLE `kv` (`key` text PRIMARY KEY, `value` text NOT NULL, `time_created` integer NOT NULL, `time_updated` integer NOT NULL)")
    base = base64.b64encode(gzip.compress(json.dumps(CATALOG).encode())).decode()
    value = {"updatedAt": 1, "digest": "d", "version": "2.4.6", "base": base,
             "dateCosts": [{"providerID": "opencode", "modelID": "dated", "cases": []}]}
    oc.execute("INSERT INTO kv VALUES ('models-dev:v5:catalog', ?, 1, 1)", (json.dumps(value),))


def make(name, sessions, with_catalog=False):
    oc = fresh(os.path.join(out, name))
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
    for sid, parent, d, cost, tokens, model in sessions:
        provider, mid = model.split("/")
        oc.execute(
            "INSERT INTO session_v2 (id, project_id, parent_id, slug, directory, title, version, cost, tokens_input, tokens_output, agent, model, time_created, time_updated) VALUES (?, 'p1', ?, 'slug', ?, 't', '2.4.6', ?, ?, ?, 'build', ?, 1, 2)",
            (sid, parent, d, cost, tokens, 10 if tokens else 0, json.dumps({"id": mid, "providerID": provider})),
        )
    if with_catalog:
        catalog(oc)
    oc.commit()
    oc.close()


make("spend_start.db", [
    ("ses_old", None, "/work/a", 1.25, 900, "anthropic/sonnet"),
    ("ses_elsewhere", None, "/work/b", 3.0, 900, "anthropic/sonnet"),
])
make("spend_later.db", [
    ("ses_old", None, "/work/a", 1.5, 1200, "anthropic/sonnet"),
    ("ses_new", None, "/work/a", 0.4, 300, "anthropic/sonnet"),
    ("ses_sub", "ses_new", "/elsewhere/sub", 0.2, 100, "anthropic/haiku"),
    ("ses_subsub", "ses_sub", "/elsewhere/sub", 0.05, 50, "anthropic/haiku"),
    ("ses_idle", None, "/work/a", 0.0, 0, "anthropic/sonnet"),
    ("ses_elsewhere", None, "/work/b", 9.0, 900, "anthropic/sonnet"),
])
make("spend_noprice.db", [
    ("ses_old", None, "/work/a", 1.25, 900, "anthropic/sonnet"),
    ("ses_local", None, "/work/a", 0.0, 400, "llamacpp/local"),
])
make("spend_free.db", [
    ("ses_free", None, "/work/a", 0.0, 500, "opencode/zen-free"),
    ("ses_lm", None, "/work/a", 0.0, 500, "lmstudio/qwen"),
    ("ses_box", None, "/work/a", 0.0, 500, "mybox/llama"),
    ("ses_paid", None, "/work/a", 1.0, 500, "anthropic/sonnet"),
], with_catalog=True)
for name, model in (("spend_unlisted.db", "mystery/model"), ("spend_dated.db", "opencode/dated"), ("spend_zeroed.db", "anthropic/sonnet")):
    make(name, [("ses_x", None, "/work/a", 0.0, 500, model)], with_catalog=True)
