import { closeSync, fstatSync, openSync, renameSync, rmSync, statSync, writeSync } from "node:fs"
import { isAbsolute } from "node:path"

const limit = 64 * 1024
const remembered = 500
const endedKept = 50
const parentsKept = 100
const isID = (v) => typeof v === "string" && /^[A-Za-z0-9_-]{1,80}$/.test(v)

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
}

const needsID = ["asked", "answered"]

function understood(r) {
  return (
    isID(r.session) &&
    (r.parent === undefined || isID(r.parent)) &&
    (needsID.includes(r.event) ? isID(r.id) : r.id === undefined)
  )
}

function lineOf(report, at) {
  return JSON.stringify({ v: 1, pid: process.pid, at: Math.floor(at), ...report }) + "\n"
}

function writer(path) {
  const parents = new Map()
  const turns = new Map()
  const questions = new Map()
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
  const forgetOld = (current) => {
    const needed = new Set()
    const need = (session) => {
      for (let s = session; s !== undefined && !needed.has(s); s = parents.get(s)?.parent) needed.add(s)
    }
    need(current)
    for (const [session, k] of turns) if (k.event === "started") need(session)
    for (const k of questions.values()) need(k.session)
    const ended = [...turns.keys()].filter((s) => !needed.has(s))
    const own = ended.filter((s) => !parents.has(s)).slice(-endedKept)
    for (const s of ended) if (!own.includes(s)) turns.delete(s)
    const unneeded = [...parents.keys()].filter((s) => !needed.has(s))
    for (const s of unneeded.slice(0, -parentsKept)) parents.delete(s)
  }
  const shorten = (line, session) => {
    forgetOld(session)
    const state = [parents, turns, questions].flatMap((kept) => [...kept.values()])
    const kept = state.map((k) => k.line).filter((l) => l !== line)
    const text = lineOf({ event: "begin" }, Date.now()) + kept.join("") + line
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
  const append = (line, session) => {
    if (!mine()) return stop()
    if (size + Buffer.byteLength(line) > limit) return shorten(line, session)
    size += put(file, line)
  }
  const remember = ({ event, session, parent, id }, line, at) => {
    const keep = (kept, key) => {
      kept.delete(key)
      kept.set(key, { event, session, parent, line, at })
    }
    if (event === "made") {
      if (parent !== undefined) keep(parents, session)
      return
    }
    if (event === "asked") return keep(questions, session + " " + id)
    if (event === "answered") {
      questions.delete(session + " " + id)
      const turn = turns.get(session)
      if (turn?.event === "started" && at > turn.at) {
        turns.set(session, { ...turn, at, line: lineOf({ event: "started", session }, at) })
      }
      return
    }
    for (const [key, k] of questions) if (k.session === session) questions.delete(key)
    keep(turns, session)
  }

  return {
    begin() {
      if (users++ > 0) return
      for (const kept of [parents, turns, questions]) kept.clear()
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
      guarded(() => {
        const report = reports[e.type](e.data)
        if (!isID(e.id) || !understood(report)) throw new Error("not understood")
        seen.add(e.id)
        if (seen.size > remembered) seen.delete(seen.values().next().value)
        const line = lineOf(report, e.created)
        remember(report, line, e.created)
        append(line, report.session)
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
