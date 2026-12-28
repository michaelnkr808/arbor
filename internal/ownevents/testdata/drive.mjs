import { copyFileSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { pathToFileURL } from "node:url"

const [reporter, scratch, events] = process.argv.slice(2)
const module = join(scratch, "reporter.mjs")
copyFileSync(reporter, module)
const plugin = (await import(pathToFileURL(module))).default
plugin.setup({
  event: {
    async *subscribe({ types }) {
      for (const e of JSON.parse(readFileSync(events, "utf8"))) if (types.includes(e.type)) yield e
      setImmediate(() => process.exit(0))
      await new Promise(() => {})
    },
  },
})
