import hashlib
import json
import os
import shutil
import sqlite3
import sys

here = os.path.dirname(os.path.abspath(__file__))
out = sys.argv[1]


def fresh(name):
    path = os.path.join(out, name)
    if os.path.exists(path):
        os.remove(path)
    return sqlite3.connect(path)


def varint(n):
    b = bytearray()
    while True:
        c = n & 0x7F
        n >>= 7
        if not n:
            b.append(c)
            return bytes(b)
        b.append(c | 0x80)


def num(n, v):
    return varint(n << 3) + varint(v)


def msg(n, b):
    return varint(n << 3 | 2) + varint(len(b)) + b


grok = fresh("grok-session.sqlite")
grok.execute("CREATE TABLE ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)")
grok.execute("CREATE TABLE cursorDiskKV (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)")


def blob(data):
    raw = data if isinstance(data, bytes) else json.dumps(data).encode()
    name = hashlib.sha256(raw).hexdigest()
    grok.execute("INSERT INTO cursorDiskKV VALUES (?, ?)", ("agentKv:blob:" + name, raw))
    return bytes.fromhex(name)


def reply(*content):
    return {"role": "assistant", "content": list(content), "id": "reply"}


def words(text):
    return {"type": "text", "text": text}


call = {"type": "tool-call", "toolCallId": "c1", "toolName": "Shell", "args": {}}
turn = [
    blob({"role": "system", "content": "s" * 6000}),
    blob({"role": "user", "content": [words("Look at the basket page.")]}),
    blob(reply(words("An older answer."))),
    blob(reply({"type": "reasoning", "text": "a private thought"}, words("The basket page adds up again. Next I test the discount."), call)),
    blob({"role": "tool", "content": [{"type": "tool-result", "result": "ok"}]}),
    blob(reply({"type": "reasoning", "text": "another thought"}, call)),
]
blob(reply(words("A draft that was undone.")))
root = blob(b"".join(msg(1, h) for h in turn) + num(26, 1))
blob(reply(words("An older answer.")))
grok.execute("INSERT INTO ItemTable VALUES ('agentHost:sessionManifest', ?)", (json.dumps({"latestRootBlobIdHex": root.hex()}),))
grok.commit()
grok.close()

agy_path = os.path.join(out, "antigravity_said.db")
shutil.copyfile(os.path.join(here, "antigravity.db"), agy_path)
agy = sqlite3.connect(agy_path)
said = b"I renamed the setting. The tests pass."
agy.execute("UPDATE steps SET step_payload = ? WHERE idx = 1", (num(1, 15) + msg(20, msg(1, said) + msg(8, said)),))
agy.execute("UPDATE steps SET step_payload = ? WHERE idx = 3", (num(1, 15) + msg(20, msg(3, b"a private thought") + msg(7, msg(1, b"c1") + msg(2, b"run_command"))),))
agy.commit()
agy.close()

oc_path = os.path.join(out, "opencode_said.db")
shutil.copyfile(os.path.join(here, "opencode.db"), oc_path)
oc = sqlite3.connect(oc_path)
for row, content in (("m4", [{"type": "text", "text": "The form saves now."}]), ("m6", [{"type": "tool", "id": "c1"}]), ("m9", [{"type": "tool", "id": "c2"}])):
    (raw,) = oc.execute("SELECT data FROM session_message WHERE id = ?", (row,)).fetchone()
    data = json.loads(raw)
    data["content"] = content
    oc.execute("UPDATE session_message SET data = ? WHERE id = ?", (json.dumps(data), row))
oc.commit()
oc.close()
