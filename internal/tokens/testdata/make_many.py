import json
import os
import shutil
import sqlite3
import sys

here = os.path.dirname(os.path.abspath(__file__))
out = os.path.join(sys.argv[1], "opencode_many.db")
shutil.copyfile(os.path.join(here, "opencode.db"), out)
db = sqlite3.connect(out)
at = 1800000000000
model = {"id": "big-pickle", "providerID": "opencode"}
for n in range(60):
    id = "ses_%026d" % n
    tokens = 1000 * (n + 1)
    db.execute(
        "INSERT INTO session_v2 (id, project_id, slug, directory, title, version, cost, tokens_input, model, time_created, time_updated) VALUES (?, 'p', 's', ?, ?, '2.4.6', 0, ?, ?, ?, ?)",
        (id, "/work/many-%d" % n, "Task %d" % n, tokens, json.dumps(model), at, at),
    )
    data = {
        "time": {"created": at, "completed": at},
        "model": model,
        "tokens": {"input": tokens, "output": 0, "reasoning": 0, "cache": {"read": 0, "write": 0}},
        "content": [{"type": "text", "text": "Shall I go on?"}],
    }
    db.execute("INSERT INTO session_message VALUES (?, ?, 'assistant', 1, ?, ?, ?)", ("msg_many_%d" % n, id, at, at, json.dumps(data)))
db.commit()
db.close()
