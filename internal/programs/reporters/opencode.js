import { closeSync, fstatSync, openSync, renameSync, rmSync, statSync, writeSync } from "node:fs"
import { isAbsolute } from "node:path"

const limit = 64 * 1024
const remembered = 500
const plain = /^[A-Za-z0-9_-]{1,80}$/
const ends = ["finished", "failed", "stopped"]

const reports = {
  "session.created": (d) => ({ event: "made", session: d.sessionID, parent: d.parentID }),
  "session.forked": (d) => ({ event: "made", session: d.sessionID }),
  "session.execution.started": (d) => ({ event: "started", session: d.sessionID }),
  "session.execution.succeeded": (d) => ({ event: "finished", session: d.sessionID }),
  "session.execution.failed": (d) => ({ event: "failed", session: d.sessionID }),
  "session.execution.interrupted": (d) => ({ event: "stopped", session: d.sessionID }),
  "permission.asked": (d) => ({ event: "asked", session: d.sessionID, id: d.id }),
  "permission.replied": (d) => ({ event: "answered", session: d.sessionID, id: d.requestID }),
  "form.created": (d) => ({ event: "asked", session: d.form.sessionID, id: d.form.id }),
  "form.replied": (d) => ({ event: "answered", session: d.sessionID, id: d.id }),
  "form.cancelled": (d) => ({ event: "answered", session: d.sessionID, id: d.id }),
  "session.shell.started": (d) => ({ event: "command", session: d.sessionID, id: d.shell.id }),
  "session.shell.ended": (d) => ({ event: "command-ended", session: d.sessionID, id: d.shell.id }),
}

const needsID = ["asked", "answered", "command", "command-ended"]

function understood(r) {
  return (
    plain.test(r.session) &&
    (r.parent === undefined || plain.test(r.parent)) &&
    (needsID.includes(r.event) ? plain.test(r.id) : r.id === undefined)
  )
}

function lineOf(report, at) {
  return JSON.stringify({ v: 1, pid: process.pid, at: Math.round(at), ...report }) + "\n"
}

function writer(path) {
  const kept = new Map()
  const seen = new Set()
  let file
  let inode
  let size = 0
  let users = 0
  let silent = false

  const put = (fd, text) => {
    const bytes = Buffer.from(text)
    if (writeSync(fd, bytes) !== bytes.length) throw new Error("short write")
    return bytes.length
  }
  const mine = () => {
    try {
      return statSync(path).ino === inode
    } catch {
      return false
    }
  }
  const stop = () => {
    silent = true
    if (file !== undefined) closeSync(file)
    file = undefined
  }
  const giveUp = () => {
    const remove = file !== undefined && mine()
    stop()
    if (remove) rmSync(path, { force: true })
  }
  const guarded = (work) => {
    if (silent) return
    try {
      work()
    } catch {
      try {
        giveUp()
      } catch {
        silent = true
      }
    }
  }
  const create = (at, text) => {
    const fd = openSync(at, "wx", 0o600)
    try {
      return { fd, inode: fstatSync(fd).ino, size: put(fd, text) }
    } catch (e) {
      closeSync(fd)
      rmSync(at, { force: true })
      throw e
    }
  }
  const use = (made) => {
    if (file !== undefined) closeSync(file)
    file = made.fd
    inode = made.inode
    size = made.size
  }
  const shorten = (line) => {
    const ended = [...kept].filter(([, k]) => ends.includes(k.event)).slice(0, -1)
    for (const [key, k] of ended) {
      kept.delete(key)
      kept.delete("made " + k.session)
    }
    const text = lineOf({ event: "begin" }, Date.now()) + [...kept.values()].map((k) => k.line).join("") + line
    if (Buffer.byteLength(text) > limit / 2) return giveUp()
    const next = path + ".new"
    rmSync(next, { force: true })
    const made = create(next, text)
    try {
      renameSync(next, path)
    } catch (e) {
      closeSync(made.fd)
      rmSync(next, { force: true })
      throw e
    }
    use(made)
  }
  const append = (line) => {
    if (!mine()) return stop()
    if (size + Buffer.byteLength(line) > limit) return shorten(line)
    size += put(file, line)
  }
  const remember = (report, line) => {
    const { event, session, id } = report
    const run = "run " + session
    const forgetQuestions = () => {
      for (const [key, k] of kept) if (k.event === "asked" && k.session === session) kept.delete(key)
    }
    const toTheEnd = () => {
      const k = kept.get(run)
      if (k === undefined) return
      kept.delete(run)
      kept.set(run, k)
    }
    const keep = (key) => {
      kept.delete(key)
      kept.set(key, { event, session, line })
    }
    if (event === "made") {
      if (report.parent !== undefined) keep("made " + session)
      return
    }
    if (event === "started" || ends.includes(event)) {
      forgetQuestions()
      keep(run)
      return
    }
    toTheEnd()
    if (event === "asked" || event === "command") keep(event + " " + id)
    if (event === "answered") kept.delete("asked " + id)
    if (event === "command-ended") kept.delete("command " + id)
  }

  return {
    begin() {
      if (users++ > 0) return
      kept.clear()
      const line = lineOf({ event: "begin" }, Date.now())
      if (file !== undefined) return guarded(() => append(line))
      if (silent) return
      try {
        use(create(path, line))
      } catch {
        silent = true
      }
    },
    over() {
      if (--users > 0) return
      guarded(() => append(lineOf({ event: "over" }, Date.now())))
    },
    tell(e) {
      if (silent || seen.has(e.id)) return
      seen.add(e.id)
      if (seen.size > remembered) seen.delete(seen.values().next().value)
      guarded(() => {
        const report = reports[e.type](e.data)
        if (!understood(report)) throw new Error("not understood")
        const line = lineOf(report, e.created)
        remember(report, line)
        append(line)
      })
    },
  }
}

export default {
  id: "arbor-own-events",
  setup(ctx) {
    const path = process.env.ARBOR_OWN_EVENTS
    if (!path || !isAbsolute(path)) return
    const writers = (globalThis[Symbol.for("arbor.own-events")] ??= new Map())
    if (!writers.has(path)) writers.set(path, writer(path))
    const out = writers.get(path)
    const listening = new AbortController()
    let going = true
    const end = () => {
      if (!going) return
      going = false
      out.over()
    }
    out.begin()
    void (async () => {
      try {
        for await (const e of ctx.event.subscribe({ types: Object.keys(reports), signal: listening.signal })) {
          if (!going) break
          if (reports[e.type] !== undefined) out.tell(e)
        }
      } catch {
        end()
      }
      end()
    })()
    return () => {
      end()
      listening.abort()
    }
  },
}
